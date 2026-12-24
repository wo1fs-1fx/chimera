package main

import (
	"crypto/ed25519"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// says is a computer's heartbeat, as far as updates go.
func says(built string, st *UpdateStatus) *heartbeatReq {
	return &heartbeatReq{Built: built, Platform: updateHere, Can: chimeraCan, updateBeat: updateBeat{Update: st}}
}

func updateOf(built string) updateManifest {
	return testManifest(built, map[string]updatePlatform{updateHere: oneProgram("chimera", []byte("x"))})
}

func TestTheHostKeepsTrackOfAnUpdate(t *testing.T) {
	h := helperTestHub(t)
	d := lender("dev1", "FX2", "Alex")
	d.Upd = nil
	h.st.Devices["dev1"], h.st.Devices["host"] = d, lender("host", "FX3", "Alex")
	h.upd.self = "host"
	view := func() *UpdateStatus {
		t.Helper()
		var v DeviceView
		v.Online = h.onlineLocked(d)
		d.updateViewLocked(&v, time.Now())
		return v.Update
	}
	state := func(want string) {
		t.Helper()
		got := ""
		if st := view(); st != nil {
			got = st.State
		}
		if got != want {
			t.Fatalf("its row says %q, want %q", got, want)
		}
	}
	m := updateOf(stampB)

	// Nothing is known of it until it has said something.
	state("")
	if n, err := h.OrderUpdate(m, []string{"dev1"}); n != 0 || err == nil || !strings.Contains(err.Error(), "too old to take updates over the network") {
		t.Errorf("asked %d, %v", n, err)
	}
	h.heardUpdateLocked(d, says(stampA, nil))
	state("")
	d.appVer = "1.4.0"
	if n, err := h.OrderUpdate(m, []string{"dev1"}); n != 0 || err == nil || !strings.Contains(err.Error(), "a later version already, Chimera 1.4.0") {
		t.Errorf("one that wouldn't take it is asked: %d, %v", n, err)
	}
	d.appVer = "1.3.0"
	if n, err := h.OrderUpdate(m, nil); n != 1 || err != nil {
		t.Fatalf("asked %d, %v", n, err)
	}
	if h.st.Devices["host"].Upd != nil {
		t.Error("the host asked itself")
	}
	state(updAsked)
	o := d.orderLocked()
	if o == nil || o.Built != stampB || o.ID == "" {
		t.Fatalf("what goes out with its next heartbeat: %+v", o)
	}
	if h.updatesGoing() != 1 {
		t.Error("the host would go before it")
	}
	if n, _ := h.OrderUpdate(m, nil); n != 1 || d.orderLocked().ID != o.ID {
		t.Error("asked a second time, it has a new order")
	}

	// How it goes.
	say := func(state string) *UpdateStatus {
		return &UpdateStatus{Order: o.ID, Built: stampB, State: state, Done: 5, Total: 10}
	}
	for _, s := range []string{updDownloading, updChecking, updWaiting, updRestarting} {
		h.heardUpdateLocked(d, says(stampA, say(s)))
		state(s)
		if going := h.updatesGoing() == 1; going != (s != updWaiting) {
			t.Errorf("%s: the host waits for it: %v", s, going)
		}
	}
	d.Upd.Since = time.Now().Add(-updateGoneAfter + time.Minute)
	d.lastSeen = time.Now().Add(-time.Hour)
	state(updRestarting)
	d.Upd.Since = time.Now().Add(-updateGoneAfter - time.Second)
	state(updGone)
	if h.updatesGoing() != 0 {
		t.Error("the host waits for one that's gone")
	}
	d.lastSeen = time.Now() // it's back, and still at it: a big app on a slow disk
	state(updRestarting)
	d.lastSeen = time.Now().Add(-time.Hour)
	if n, _ := h.OrderUpdate(m, []string{"dev1"}); n != 1 || d.orderLocked().ID == o.ID {
		t.Error("one that's gone can't be asked again")
	}

	// It comes back with the new build.
	d.lastSeen = time.Now()
	h.heardUpdateLocked(d, says(stampB, nil))
	state(updUpdated)
	if d.orderLocked() != nil {
		t.Error("it's asked for what it has")
	}
	if _, err := h.OrderUpdate(m, []string{"dev1"}); err == nil || !strings.Contains(err.Error(), "runs that build already") {
		t.Errorf("asked for what it runs: %v", err)
	}
	d.Upd.Done = time.Now().Add(-updateSaidFor)
	state("")

	// A failed one stays to be read until it's tried again, and trying again is a new order.
	m = updateOf(stampC)
	_, _ = h.OrderUpdate(m, nil)
	o = d.orderLocked()
	failed := says(stampB, &UpdateStatus{Order: o.ID, Built: stampC, State: updFailed, Error: "no room"})
	h.heardUpdateLocked(d, failed)
	state(updFailed)
	if d.orderLocked() != nil || h.updatesGoing() != 0 {
		t.Error("the computer is through with its order, and still gets it")
	}
	if n, _ := h.OrderUpdate(m, []string{"dev1"}); n != 1 || d.orderLocked().ID == o.ID {
		t.Error("a failed one can't be tried again")
	}
	state(updAsked) // not the failure of the order before
	h.heardUpdateLocked(d, failed)
	state(updAsked)

	// One it's through with, and says no more of: its person pressed something else there, say. The host heard
	// nothing of how that went, and doesn't wait for it, or show it as begun.
	over := says(stampB, nil)
	over.UpdateOver = d.orderLocked().ID
	h.heardUpdateLocked(d, over)
	state("")
	if d.orderLocked() != nil || h.updatesGoing() != 0 {
		t.Error("the host waits for a computer that's through with its order")
	}
	_, _ = h.OrderUpdate(m, nil)
	h.heardUpdateLocked(d, over)
	state(updAsked)

	// Taken back: what the computer still says of it isn't shown any more.
	h.heardUpdateLocked(d, says(stampB, &UpdateStatus{Order: d.orderLocked().ID, Built: stampC, State: updWaiting}))
	was := *d.Upd.Status
	h.CancelUpdate([]string{"dev1"})
	state("")
	h.heardUpdateLocked(d, says(stampB, &was))
	state("")
	// But not one that's on its way out already.
	_, _ = h.OrderUpdate(m, nil)
	h.heardUpdateLocked(d, says(stampB, &UpdateStatus{Order: d.orderLocked().ID, Built: stampC, State: updRestarting}))
	h.CancelUpdate(nil)
	if h.updatesGoing() != 1 {
		t.Error("the host doesn't wait for one that restarts")
	}
	// One that its own person pressed there is shown without an order.
	h.heardUpdateLocked(d, says(stampB, &UpdateStatus{Order: pressedHere + "1", Built: stampC, State: updDownloading}))
	state(updDownloading)

	// Somebody put a 1.2.0 back on it by hand. It will never say a word of its order, and the host waits for none.
	h.CancelUpdate(nil)
	h.heardUpdateLocked(d, says(stampB, nil))
	if n, _ := h.OrderUpdate(m, nil); n != 1 {
		t.Fatal("it isn't asked")
	}
	h.heardUpdateLocked(d, &heartbeatReq{Name: "FX2", AppVersion: "1.2.0", Built: stampA, Platform: updateHere, Can: []string{"think"}})
	state("")
	if d.orderLocked() != nil || h.updatesGoing() != 0 {
		t.Error("the host waits for a computer that knows nothing of updates")
	}
}

// A new build that came up, and then stopped by itself again and again: the computer goes back to the one before,
// and the host's row says so and why, not that it's updated, or just an older build.
func TestTheHostHearsWhenANewBuildGoesBackLater(t *testing.T) {
	h := helperTestHub(t)
	d := lender("dev1", "FX2", "Alex")
	d.Upd, d.lastSeen = nil, time.Now()
	h.st.Devices["dev1"] = d
	h.heardUpdateLocked(d, says(stampA, nil))
	if n, err := h.OrderUpdate(updateOf(stampB), nil); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	order := d.orderLocked().ID
	shows := func(state, why string) {
		t.Helper()
		var v DeviceView
		d.updateViewLocked(&v, time.Now())
		if v.Update == nil || v.Update.State != state || v.Update.Error != why {
			t.Errorf("its row says %+v, want %s %q", v.Update, state, why)
		}
	}
	h.heardUpdateLocked(d, says(stampA, &UpdateStatus{Order: order, Built: stampB, State: updRestarting}))
	over := says(stampB, nil)
	over.UpdateOver = order
	h.heardUpdateLocked(d, over)
	shows(updUpdated, "")
	const why = "The new build stopped by itself again and again."
	h.heardUpdateLocked(d, says(stampA, &UpdateStatus{Order: order, Built: stampB, State: updFailed, Error: why}))
	shows(updFailed, why)
	if n, _ := h.OrderUpdate(updateOf(stampB), []string{"dev1"}); n != 1 || d.orderLocked().ID == order {
		t.Error("it can't be tried again")
	}
	shows(updAsked, "")
}

func TestWhatAnUpdateIsWaitingForOutlivesTheHost(t *testing.T) {
	file := filepath.Join(t.TempDir(), "hub.json")
	h := NewHub(file, 0)
	d := &hubDevice{ID: "dev1", Name: "FX2", Token: "t1", Owner: "Alex"}
	h.st.Devices["dev1"] = d
	h.mu.Lock()
	h.heardUpdateLocked(d, says(stampA, nil))
	h.mu.Unlock()
	if n, err := h.OrderUpdate(updateOf(stampB), nil); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	order := d.orderLocked()

	// The host restarts while that computer is asleep: its row still says so, and it gets its order.
	h = NewHub(file, 0)
	d = h.st.Devices["dev1"]
	if got := d.orderLocked(); got == nil || got.ID != order.ID || got.Built != stampB {
		t.Fatalf("after the host's restart: %+v", got)
	}
	var v DeviceView
	d.updateViewLocked(&v, time.Now())
	if v.Built != stampA || v.Platform != updateHere || !v.UpdateCan || v.Update == nil || v.Update.State != updAsked {
		t.Errorf("its row after the host's restart: %+v", v)
	}
	if h.updatesGoing() != 0 {
		t.Error("the host waits for a computer that's asleep")
	}
	// But it may be in the middle of fetching it: nobody knows until everyone has had the time to say.
	h.SetUpdates("host", newUpdateStore(t.TempDir()), nil, nil, nil)
	if h.updatesGoing() != 1 {
		t.Error("restarted in the middle of Update all, the host goes before the others")
	}
	h.upd.since = time.Now().Add(-offlineAfter)
	if h.updatesGoing() != 0 {
		t.Error("the host goes on waiting for a computer that's asleep")
	}

	// Nobody waits for it for ever.
	d.Upd.Order.At = time.Now().Add(-updateOrderLife + time.Minute)
	h.heardUpdateLocked(d, says(stampA, nil))
	if d.orderLocked() == nil {
		t.Error("its order ran out too early")
	}
	d.Upd.Order.At = time.Now().Add(-updateOrderLife - time.Minute)
	h.heardUpdateLocked(d, says(stampA, nil))
	if d.orderLocked() != nil {
		t.Error("a week later it would still restart by itself")
	}
}

func TestWhatAComputerSaysOfItsUpdateIsKeptShort(t *testing.T) {
	long := strings.Repeat("x", 100_000)
	got := (&UpdateStatus{Order: long, Built: long, State: updWaiting, Done: 9e18, Total: 8e18, Error: long,
		Waiting: []string{long, "b", "c", "d", "e", "f", "g", "h"}}).clean()
	if b, _ := json.Marshal(got); len(b) > 1200 || len(got.Waiting) != 6 || got.Total != updateBytesMax || got.Done != got.Total {
		t.Errorf("%d bytes are kept: %.300s", len(b), b)
	}
	if got := (&UpdateStatus{State: updDownloading, Done: -5, Total: -1}).clean(); got.Done != 0 || got.Total != 0 || updateWords(got, true) != "Downloading" {
		t.Errorf("less than nothing: %+v", got)
	}
	for _, s := range []string{"", updAsked, updUpdated, updGone, "<b>done</b>", long} { // the host's own words among them
		if got := (&UpdateStatus{State: s}).clean(); got != nil {
			t.Errorf("a computer can say %.20q of itself", s)
		}
	}
	h := helperTestHub(t)
	d := lender("dev1", "FX2", "Alex")
	hb := says(long, nil)
	hb.Platform, hb.UpdateNo = long, long
	h.heardUpdateLocked(d, hb)
	if b, _ := json.Marshal(d.Upd); len(b) > 500 {
		t.Errorf("%d bytes are kept of it", len(b))
	}
}

// A computer on 1.2.0 sends no word of updates, and what it gets back holds none it would trip over.
func TestAnOlderChimeraInTheNetworkIsntAskedForUpdates(t *testing.T) {
	r := newUpdateRig(t)
	r.put(t, r.host, stampB)
	r.beat(r.host)
	old := r.app(t, stampA)
	r.join(t, old, "FX1")
	c, err := old.node.client()
	if err != nil {
		t.Fatal(err)
	}
	const words = `{"name":"FX1","app_version":"1.2.0","can":["think","no_shift","images"]}`
	var answer map[string]json.RawMessage
	if _, err := c.call(t.Context(), "POST", "/v1/heartbeat", json.RawMessage(words), &answer); err != nil {
		t.Fatal(err)
	}
	if answer["update"] != nil {
		t.Errorf("it's asked for %s", answer["update"])
	}
	if n, err := r.host.updates.Send(nil, true); n != 1 || err != nil { // the host itself
		t.Errorf("asked %d: %v", n, err)
	}
	r.host.updates.Cancel(nil)
	if n, err := r.host.updates.Send([]string{old.config().DeviceID}, false); n != 0 || err == nil || !strings.Contains(err.Error(), "FX1: its Chimera is too old") {
		t.Errorf("asked %d: %v", n, err)
	}
	// And a computer with updates in a network whose host is a 1.2.0 says and offers nothing there.
	mine := r.app(t, stampB)
	mine.updates.heard(&NetSnapshot{Network: NetInfo{Can: []string{"think"}}})
	mine.updates.mu.Lock()
	defer mine.updates.mu.Unlock()
	if mine.updates.hubCan || mine.updates.offers != "" || mine.updates.st.State != "" {
		t.Error("it did something with an older host")
	}
}

func TestTheWordsOnAComputersRow(t *testing.T) {
	ready := updateOf(stampB)
	ready.Version = "1.3.1"
	failed := func(err string) *UpdateStatus { return &UpdateStatus{Built: stampB, State: updFailed, Error: err} }
	const mine, host, looking = 0, 1, 2 // whose page it is: the computer's own, the host's, or another's
	for _, c := range []struct {
		name                string
		st                  *UpdateStatus
		version, built, no  string
		can, online         bool
		page                int
		words, tip, presses string
	}{
		{"an older version", nil, "1.3.0", stampA, "", true, true, host, "Chimera 1.3.0", "It runs the Chimera built " + madeAtWords(stampA) + ".", "update"},
		{"an older build of the same", nil, "1.3.1", stampA, "", true, true, host, "An older build", "", "update"},
		{"its own page", nil, "1.3.1", stampA, "", true, true, mine, "An older build", "", "update"},
		{"another computer's page", nil, "1.3.0", stampA, "", true, true, looking, "Chimera 1.3.0", "", ""},
		{"the same build", nil, "1.3.1", stampB, "", true, true, host, "", "", ""},
		{"a later one", nil, "1.3.2", stampC, "", true, true, host, "", "", ""},
		{"a later version, though it was built before", nil, "1.4.0", stampA, "", true, true, host, "", "", ""},
		{"1.2.0", nil, "1.2.0", "", "", false, true, host, "Update this one by hand once", "from then on it can.", ""},
		{"1.2.0, and off", nil, "1.2.0", "", "", false, false, host, "", "", ""},
		{"never seen", nil, "", "", "", false, false, host, "", "", ""},
		{"it can't", nil, "1.3.0", stampA, "the disk is full", true, true, host, "Can't update itself: the disk is full", "can't update itself there: the disk is full.", ""},
		{"it's off, and older", nil, "1.3.0", stampA, "", true, false, host, "Chimera 1.3.0", "", "update"},
		{"asked", &UpdateStatus{State: updAsked}, "1.3.0", stampA, "", true, true, host, "Starting", "", "cancel"},
		{"asked, and off", &UpdateStatus{State: updAsked}, "1.3.0", stampA, "", true, false, host, "Updates when it's back", "", "cancel"},
		{"downloading", &UpdateStatus{State: updDownloading, Done: 42, Total: 99}, "1.3.0", stampA, "", true, true, host, "Downloading 42%", "", "cancel"},
		{"downloading, on another's page", &UpdateStatus{State: updDownloading, Done: 1, Total: 3}, "1.3.0", stampA, "", true, true, looking, "Downloading 33%", "", ""},
		{"downloading, and off since", &UpdateStatus{State: updDownloading, Done: 42, Total: 99}, "1.3.0", stampA, "", true, false, host, "Updates when it's back", "", "cancel"},
		{"waiting, and off since", &UpdateStatus{State: updWaiting, Waiting: []string{"a reply is being written"}}, "1.3.0", stampA, "", true, false, host, "Updates when it's back", "", "cancel"},
		{"checking", &UpdateStatus{State: updChecking}, "1.3.0", stampA, "", true, true, host, "Checking", "", "cancel"},
		{"waiting for one thing", &UpdateStatus{State: updWaiting, Waiting: []string{"a reply is being written"}}, "1.3.0", stampA, "", true, true, host, "Waiting: a reply is being written", "as soon as that's over", "cancel"},
		{"waiting for three", &UpdateStatus{State: updWaiting, Waiting: []string{"a reply is being written", "b", "c"}}, "1.3.0", stampA, "", true, true, host, "Waiting: a reply is being written and 2 more", "a reply is being written; b; c.", "cancel"},
		{"restarting", &UpdateStatus{State: updRestarting}, "1.3.0", stampA, "", true, true, host, "Restarting", "", ""},
		{"updated", &UpdateStatus{State: updUpdated, Built: stampB}, "1.3.1", stampB, "", true, true, host, "Updated to 1.3.1", "", ""},
		{"updated, and it doesn't say its version", &UpdateStatus{State: updUpdated, Built: stampB}, "", stampB, "", true, true, host, "Updated", "", ""},
		{"gone", &UpdateStatus{State: updGone, Built: stampB}, "1.3.0", stampA, "", true, false, host, "Didn't come back", "", "again"},
		{"failed", failed("no room."), "1.3.0", stampA, "", true, true, host, "Failed: no room", "Its update failed: no room. It runs the build it had.", "again"},
		{"failed, on another's page", failed("no room."), "1.3.0", stampA, "", true, true, looking, "Failed: no room", "", ""},
		{"failed, and since then put on by hand", failed("no room."), "1.3.1", stampB, "", true, true, host, "", "", ""},
		{"failed, and a newer one has come since", &UpdateStatus{Built: "2026-12-20T09:00:00Z", State: updFailed, Error: "x"}, "1.3.1", stampA, "", true, true, host, "An older build", "It runs the Chimera built", "update"},
		{"declined", &UpdateStatus{Built: stampB, State: updDeclined}, "1.3.0", stampA, updatesOffThere, true, true, host, "Takes no updates from the network", "", ""},
		{"off there, on its own page", nil, "1.3.0", stampA, updatesOffThere, true, true, mine, "Chimera 1.3.0", "", "update"},
		{"off there", nil, "1.3.0", stampA, updatesOffThere, true, true, host, "Takes no updates from the network", "switched off there, in its Settings.", ""},
	} {
		row, ok := updateRowOf(c.st, c.version, c.built, c.no, c.can, c.online, c.page == mine, c.page == host, &ready)
		if ok != (c.words != "") || row.Words != c.words && ok || !strings.Contains(row.Tip, c.tip) || row.Press != c.presses && ok {
			t.Errorf("%s: %+v %v", c.name, row, ok)
		}
	}
	// Without an update to go to there's nothing to say, but for one that's under way.
	if row, ok := updateRowOf(nil, "1.2.0", "", "", false, true, false, true, nil); ok {
		t.Errorf("no update: %+v", row)
	}
	if row, ok := updateRowOf(failed("x"), "1.3.0", stampA, "", true, true, false, true, nil); !ok || row.Press != "" {
		t.Errorf("no update any more: %+v %v", row, ok)
	}
}

func TestWhenAllRunTheSameThereIsNothingToSee(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	view := func(a *App) string {
		r.beat(r.host)
		r.beat(a)
		a.node.mu.Lock()
		defer a.node.mu.Unlock()
		b, _ := json.Marshal(a.updates.view(a.node.snap))
		return string(b)
	}
	const nothing = `{"on":true,"takes":true}`
	for _, a := range []*App{r.host, fx2} {
		if got := view(a); got != nothing {
			t.Errorf("the same build everywhere, and the page gets %s", got)
		}
	}
	// The update everybody runs already changes nothing either.
	r.put(t, r.host, stampB)
	r.host.updates.stamp, fx2.updates.stamp = stampB, stampB
	for _, a := range []*App{r.host, fx2} {
		_ = view(a)
	}
	r.hub.mu.Lock()
	for _, d := range r.hub.st.Devices {
		d.Upd.Done = time.Time{} // "Updated" has gone from their rows
	}
	r.hub.mu.Unlock()
	for _, a := range []*App{r.host, fx2} {
		if got := view(a); got != nothing {
			t.Errorf("all on the newest, and the page gets %s", got)
		}
	}
	// A build that was made without a key says so.
	r.host.updates.store.keys = func() []ed25519.PublicKey { return nil }
	if v := r.host.updates.view(nil); v.Takes {
		t.Error("a build without a key says it takes updates")
	}
}

func TestUpdateAllIsForTheHostThatFailedToo(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	r.put(t, r.host, stampB)
	for _, a := range []*App{r.host, fx2} {
		a.updates.over(updateJob{order: pressedHere + "1", built: stampB, hand: true}, UpdateStatus{State: updFailed, Error: "x."})
	}
	r.beat(fx2)
	r.beat(r.host)
	r.host.node.mu.Lock()
	v := r.host.updates.view(r.host.node.snap)
	r.host.node.mu.Unlock()
	if v.All != 2 || v.Mine == nil || v.Mine.Press != "again" || v.Rows[fx2.config().DeviceID].Press != "again" {
		t.Errorf("both failed: %+v", v)
	}
}

func TestAnUpdateHeldByAnOlderHost(t *testing.T) {
	// The host has the update; FX2 is only a member: its page shows its own row with a button, the
	// others' without, and can't order any.
	r := newUpdateRig(t)
	fx1, fx2 := r.app(t, stampA), r.app(t, stampA)
	r.join(t, fx1, "FX1")
	r.join(t, fx2, "FX2")
	r.put(t, r.host, stampB)
	r.beat(r.host)
	r.beat(fx1)
	r.beat(fx2)
	fx2.node.mu.Lock()
	v := fx2.updates.view(fx2.node.snap)
	fx2.node.mu.Unlock()
	if v.All != 0 || v.Ready == nil || v.Ready.Built != stampB || v.Mine == nil || v.Mine.Press != "update" {
		t.Fatalf("a member's page: %+v", v)
	}
	for id, row := range v.Rows {
		if mine := id == fx2.config().DeviceID; mine != (row.Press == "update") {
			t.Errorf("a member's page has a button for %s: %+v", id, row)
		}
	}
	if n, err := fx2.updates.Send(nil, true); n != 0 || err == nil || !strings.Contains(err.Error(), "Only the computer that hosts") {
		t.Errorf("a member asked %d: %v", n, err)
	}
	if err := fx2.updates.Install(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it's on its way", func() bool { return r.status(fx2).State != "" })
	r.beat(fx2)
	r.beat(r.host)
	if row := r.row(r.host, fx2); row.State == "" || row.State == updOld {
		t.Errorf("the host doesn't see that FX2 updates itself: %+v", row)
	}
}

// What the page draws of it, from what's really sent (testdata/web_updates_test.js).
func TestThePageShowsWhichComputersNeedAnUpdate(t *testing.T) {
	ready := updateOf(stampB)
	ready.Version = "1.3.1"
	row := func(st *UpdateStatus, version, built string, can, online, mine, host bool) updateRow {
		r, ok := updateRowOf(st, version, built, "", can, online, mine, host, &ready)
		if !ok {
			t.Fatalf("no row for %+v %s %s", st, version, built)
		}
		return r
	}
	older := func(online, mine, host bool) updateRow { return row(nil, "1.3.0", stampA, true, online, mine, host) }
	going := func(done int64) UpdatesView {
		me := row(&UpdateStatus{State: updWaiting, Waiting: []string{"the other computers go first"}}, "1.3.0", stampA, true, true, true, true)
		return UpdatesView{On: true, Takes: true, Ready: &updateReady{Version: "1.3.1", Built: stampB}, Mine: &me, Rows: map[string]updateRow{"me": me,
			"a": row(&UpdateStatus{Built: stampB, State: updDownloading, Done: done, Total: 100}, "1.3.0", stampA, true, true, false, true),
			"b": row(&UpdateStatus{Built: stampB, State: updAsked}, "1.3.0", stampA, true, false, false, true)}}
	}
	mine, member := older(true, true, true), older(true, true, false)
	reply := row(&UpdateStatus{State: updWaiting, Waiting: []string{"a reply is being written"}}, "1.3.0", stampA, true, true, true, false)
	cant, _ := updateRowOf(nil, "1.3.0", stampA, "the update holds no Chimera for its system", true, true, true, false, &ready)
	new := &updateReady{Version: "1.3.1", Built: stampB}
	pageAgrees(t, "web_updates_test.js", map[string]UpdatesView{
		"nothing":  {On: true, Takes: true},
		"no_key":   {On: true, No: "it was built without an update key"},
		"cant":     {On: true, Takes: true, No: "/opt/chimera can't be written to"},
		"off":      {Takes: true},
		"going":    going(42),
		"going_on": going(43),
		"ready": {On: true, Takes: true, Ready: new, Mine: &mine, All: 3, Rows: map[string]updateRow{
			"me": mine, "a": older(true, false, true), "b": older(false, false, true), "old": row(nil, "1.2.0", "", false, true, false, true)}},
		"failed": {On: true, Takes: true, Ready: new, All: 1, Rows: map[string]updateRow{
			"a": row(&UpdateStatus{Built: stampB, State: updFailed, Error: "no room."}, "1.3.0", stampA, true, true, false, true),
			"b": row(&UpdateStatus{Built: stampB, State: updUpdated}, "1.3.1", stampB, true, true, false, true)}},
		"member":        {On: true, Takes: true, Ready: new, Mine: &member, Rows: map[string]updateRow{"me": member, "a": older(true, false, false)}},
		"alone":         {On: true, Takes: true, Ready: new, Mine: &member},
		"alone_waiting": {On: true, Takes: true, Ready: new, Mine: &reply},
		"cant_take":     {On: true, Takes: true, Ready: new, Mine: &cant},
	})
}
