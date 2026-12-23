package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Cancel, pressed on the computer that's being updated, holds: the host's order isn't begun again with its next
// word, and a later press on the host is a new one.
func TestCancelOnTheComputerItselfHolds(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	r.put(t, r.host, stampB)
	defer fx2.underWay("a model is being downloaded")()
	id := fx2.config().DeviceID
	waits := func(what string) {
		t.Helper()
		if n, err := r.host.updates.Send([]string{id}, false); n != 1 {
			t.Fatal(what, err)
		}
		eventually(t, what, func() bool { r.beat(fx2); return r.status(fx2).State == updWaiting })
	}
	waits("FX2 waits")
	fx2.updates.Cancel([]string{id})
	for range 5 {
		r.beat(fx2)
		time.Sleep(20 * time.Millisecond)
		if st := r.status(fx2); st.State != "" {
			t.Fatalf("it was called off there, and goes on: %+v", st)
		}
	}
	if row := r.row(r.host, fx2); row.State != updOld || row.Press != "update" {
		t.Errorf("its row on the host: %+v", row)
	}
	waits("FX2 waits again, once it's asked again")
	// What the host asked for and its own person pressed too is called off there as well.
	if err := fx2.updates.Install(); err != nil {
		t.Fatal(err)
	}
	fx2.updates.Cancel([]string{id})
	r.beat(fx2)
	r.beat(fx2)
	if st, row := r.status(fx2), r.row(r.host, fx2); st.State != "" || row.State != updOld {
		t.Errorf("pressed on both, called off there: %+v, and on the host %+v", st, row)
	}
}

// An update that a computer's own person pressed isn't the host's to call off: its page offers no Cancel for it,
// and shows it going on when only the host's own word for it is taken back.
func TestTheHostDoesntOfferToCancelWhatWasPressedThere(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	r.put(t, r.host, stampB)
	r.beat(r.host)
	defer fx2.underWay("a model is being downloaded")()
	id := fx2.config().DeviceID
	r.beat(fx2)
	if err := fx2.updates.Install(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "FX2 waits", func() bool { return r.status(fx2).State == updWaiting })
	own := func(when string) {
		t.Helper()
		r.beat(fx2)
		if row := r.row(r.host, fx2); row.State != updWaiting || row.Press != "" || !strings.HasSuffix(row.Tip, "Update was pressed on that computer itself, and Cancel is there too.") {
			t.Errorf("%s, on the host: %+v", when, row)
		}
		if row := r.row(fx2, fx2); row.State != updWaiting || row.Press != "cancel" {
			t.Errorf("%s, there: %+v", when, row)
		}
	}
	own("pressed there")
	if n, err := r.host.updates.Send([]string{id}, false); n != 1 {
		t.Fatal(err)
	}
	r.beat(fx2)
	r.beat(fx2)
	if row := r.row(r.host, fx2); row.State != updWaiting || row.Press != "cancel" {
		t.Errorf("asked for by the host too: %+v", row)
	}
	r.host.updates.Cancel([]string{id})
	r.beat(fx2)
	own("the host took its word back")
}

// A file that can't be written on this computer isn't the network's fault: it isn't tried for minutes, and the
// row says what's wrong with it.
func TestTroubleWithTheDiskIsntTakenForTheNetworks(t *testing.T) {
	r := newUpdateRig(t)
	for _, err := range []error{
		&fs.PathError{Op: "write", Path: "blobs/x.part", Err: errors.New("input/output error")},
		&os.LinkError{Op: "rename", Old: "blobs/x.part", New: "blobs/x", Err: fs.ErrPermission},
	} {
		tries := 0
		if got := r.host.updates.persist(context.Background(), nil, func() error { tries++; return err }); !errors.Is(got, err) || tries != 1 {
			t.Errorf("%v: %v after %d tries", err, got, tries)
		}
	}
	if os.Getuid() == 0 {
		return // everything can be written to
	}
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	r.put(t, r.host, stampB)
	r.beat(fx2)
	dir := filepath.Join(fx2.updates.store.dir, ".getting-"+updateName(stampB), "blobs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := r.host.updates.store.madeAt(stampB)
	if err := os.WriteFile(filepath.Join(filepath.Dir(dir), "manifest.json"), p.raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	t0 := time.Now()
	if err := fx2.updates.Install(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it says so", func() bool { return r.status(fx2).State == updFailed })
	if st := r.status(fx2); !strings.Contains(st.Error, "permission denied") || time.Since(t0) > 10*time.Second {
		t.Errorf("after %s: %+v", time.Since(t0).Round(time.Millisecond), st)
	}
}

// A byte that changes on a disk after an update came: a computer that got it from the host fetches that file again
// with its next try, and putting the same update on the host once more makes its copy right.
func TestAFileTheDiskSpoiltIsPutRight(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	prog := []byte(scriptChimera("1.3.1", stampB) + "#" + strings.Repeat("x", 1<<20) + "\n")
	from := writeUpdate(t, r.key, testManifest(stampB, map[string]updatePlatform{updateHere: oneProgram("chimera", prog)}), prog)
	spoil := func(a *App) string {
		t.Helper()
		file := a.updates.store.madeAt(stampB).blob(sumOf(prog))
		b := append([]byte{}, prog...)
		b[5000] ^= 1
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	put := func() {
		t.Helper()
		if _, err := r.host.updates.store.add(from, "1.3.0", stampA); err != nil {
			t.Fatal(err)
		}
	}
	put()
	defer fx2.underWay("a model is being downloaded")()
	try := func(state string) {
		t.Helper()
		r.beat(fx2)
		if err := fx2.updates.Install(); err != nil {
			t.Fatal(err)
		}
		eventually(t, state, func() bool { return r.status(fx2).State == state })
	}
	try(updWaiting)
	fx2.updates.Cancel([]string{fx2.config().DeviceID})
	spoil(fx2)
	try(updFailed)
	if st := r.status(fx2); !strings.Contains(st.Error, "isn't the one that was signed") {
		t.Errorf("%+v", st)
	}
	n := r.seen.count("GET /v1/update/files/")
	try(updWaiting)
	if got := r.seen.count("GET /v1/update/files/"); got != n+1 {
		t.Errorf("it fetched %d files again, want the one", got-n)
	}
	file := spoil(r.host)
	put()
	if fileSum(file) != sumOf(prog) {
		t.Error("the update was put on once more, and the host still has the spoilt file")
	}
}
