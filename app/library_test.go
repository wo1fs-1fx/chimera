package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The host decides on an entry while a check of it is still going (the biggest model can take minutes): that stands,
// whatever the check says then. It didn't: an entry flagged by hand came back verified, and long tasks used it.
func TestTheHostsWordOnAnEntryStands(t *testing.T) {
	h := helperTestHub(t)
	host := lender("aaaa", "Studio", "Alex", bigM)
	h.st.Owner, host.Local = "Alex", true
	h.st.Devices["aaaa"] = host
	add := func(kind, content string) (*LibEntry, *libJob, *hubStep) {
		t.Helper()
		e := h.newEntryLocked(libAddReq{Kind: kind, Title: "Grease " + content, Content: content, Language: "python"}, LibSource{Owner: "Alex"})
		j := h.lib.Jobs[len(h.lib.Jobs)-1]
		st := h.jobStepLocked(j)
		st.Assigned, st.Status = "aaaa", "done"
		return e, j, st
	}
	review := func(e *LibEntry, action string) {
		t.Helper()
		rr := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/v1/library/"+e.ID+"/review", strings.NewReader(`{"action":"`+action+`"}`))
		r.SetPathValue("id", e.ID)
		h.handleLibReview(rr, r, host)
		if rr.Code != 200 {
			t.Fatalf("%s: %d %s", action, rr.Code, rr.Body)
		}
	}
	pass, fail := `{"verdict":"pass","reasons":"fine"}`, `{"verdict":"fail","reasons":"wrong"}`

	e, _, st := add("lesson", "one")
	st.Text.WriteString(pass)
	st.onDone(h, st)
	if e.Status != "verified" || len(h.lib.Jobs) != 0 {
		t.Fatalf("a check nobody got ahead of: %+v", e)
	}
	e, _, st = add("lesson", "two")
	review(e, "flag")
	st.Text.WriteString(pass)
	st.onDone(h, st)
	if e.Status != "flagged" || len(h.lib.Jobs) != 0 || len(e.Checks) != 0 {
		t.Fatalf("flagged by the host, then passed by the check that was going: %+v", e)
	}
	e, _, st = add("lesson", "three")
	review(e, "approve")
	st.Text.WriteString(fail)
	st.onDone(h, st)
	if e.Status != "verified" || e.Flag != "" {
		t.Fatalf("approved by the host, then failed: %+v", e)
	}
	// A script's test run is a check too.
	e, _, st = add("snippet", "print(1)")
	st.Text.WriteString(pass)
	st.onDone(h, st)
	if len(h.lib.Jobs) != 1 || h.lib.Jobs[0].Kind != "run" {
		t.Fatalf("a script that passed its review is test-run: %+v", h.lib.Jobs)
	}
	st = h.jobStepLocked(h.lib.Jobs[0])
	st.Assigned, st.Status = "aaaa", "done"
	review(e, "flag")
	st.Text.WriteString(`{"ok":true,"summary":"ran"}`)
	st.onDone(h, st)
	if e.Status != "flagged" {
		t.Fatalf("flagged while it was test-run: %+v", e)
	}
	// Check again starts one new check, whatever was going.
	e, old, st := add("lesson", "four")
	review(e, "recheck")
	review(e, "recheck")
	if len(h.lib.Jobs) != 1 || h.lib.Jobs[0] == old {
		t.Fatalf("checked again: %d checks waiting", len(h.lib.Jobs))
	}
	st.Text.WriteString(fail)
	st.onDone(h, st)
	if e.Status != "unverified" || len(h.lib.Jobs) != 1 {
		t.Fatalf("the check from before was heard: %+v", e)
	}
}

// The lists of the Library, of the 3D editor and of what can be undone, each cut short as the computer went down: the next save writes over them, so a copy is kept.
func TestAListThatCantBeReadIsKept(t *testing.T) {
	data := t.TempDir()
	cut := []byte("[{\"id\": \"knight-1\", \"name\": \"kni\x00\x00\x00")
	write := func(rel string, b []byte) string {
		p := filepath.Join(data, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := &App{dataDir: data}
	for rel, change := range map[string]func(){
		"shelf/shelf.json": func() {
			if _, err := newShelf(data).Add(assetMade{assetAsk: assetAsk{Name: "crate", Kind: kindObject, Look: "a crate"}, Data: []byte("glb")}); err != nil {
				t.Fatal(err)
			}
		},
		"styles/grades.json": func() {
			if err := NewStyleStore(data).save(NewStyleStore(data).load()); err != nil {
				t.Fatal(err)
			}
		},
		"docs/collections.json": func() {
			d := NewDocStore(a, data)
			if err := d.saveLocked(); err != nil {
				t.Fatal(err)
			}
		},
		"skills.json": func() { NewSkillStore(a, data).saveLocked() },
		"memory.json": func() {
			if _, _, err := NewMemoryStore(data).Add("scenes are in metres", "person", true); err != nil {
				t.Fatal(err)
			}
		},
		"sessions/groups.json": func() {
			if _, err := NewSessionStore(data).AddGroup("Tests"); err != nil {
				t.Fatal(err)
			}
		},
		"grants.json": func() {
			if err := NewGrantStore(data).Add(Grant{Kind: "folder", What: "/x"}); err != nil {
				t.Fatal(err)
			}
		},
		"file-undo.json": func() {
			if err := a.undos().keep(fileUndo{ID: "1"}); err != nil {
				t.Fatal(err)
			}
		},
		"engine-settings.json": func() {
			write("engines.json", []byte(`[{"id":"one","name":"One","command":["/usr/bin/false"],"port":30999,"context":8192}]`))
			yes := true
			if _, err := NewEngineManager(a, data).SetLend("one", &yes, nil); err != nil {
				t.Fatal(err)
			}
		},
		"library.json": func() { loadLibrary(filepath.Join(data, "library.json")).save() },
		"edit3d/originals/index.json": func() { // what Put back gives
			if err := (&Edit3D{dir: filepath.Join(data, "edit3d")}).keepOriginal("shelf:crate-1", "crate.glb", []byte("glb"), nil); err != nil {
				t.Fatal(err)
			}
		},
	} {
		p := write(rel, cut)
		change()
		if b, err := os.ReadFile(p); err != nil || !json.Valid(b) {
			t.Fatalf("%s: not saved anew: %q, %v", rel, b, err)
		}
		if b, err := os.ReadFile(p + ".unreadable"); err != nil || !bytes.Equal(b, cut) {
			t.Fatalf("%s: what was there isn't kept: %q, %v", rel, b, err)
		}
	}
	// One entry that makes no sense doesn't take the others with it, at this start or the next.
	p := write("shelf/shelf.json", []byte(`[{"id":"a-1","name":"a","file":"a-1.glb"},{"id":"b-1","name":"b","file":"b-1.glb","facts":{"character":{"bones":23}}},{"id":"c-1","name":"c","file":"c-1.glb"}]`))
	for range 2 {
		if l := newShelf(data).List(); len(l) != 3 {
			t.Fatalf("the shelf shows %d of its 3", len(l))
		}
	}
	if !fileExists(p + ".unreadable") {
		t.Fatal("the list as it was isn't kept")
	}
}
