//go:build !windows

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// A model file of the person's goes the whole way: added with a click (bigmodels_add.go), run on InferSSD
// (inferssd_engine.go) on a port that nothing else has, and taken off again, with nothing left but the file itself.
func TestABigModelOfThePersonsFromItsFileToItsEnd(t *testing.T) {
	a, p := ssdApp(t)
	quickBig(t)
	ctx, dir := context.Background(), filepath.Join(t.TempDir(), "Alex's models")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(dir, "Made-Up-35B.gguf")
	makeTinyModel(t, first, tinyTemplate, 1)
	facts, _ := json.Marshal(fakeModel{Facts: fmt.Sprintf(madeUpFacts, "", "")})
	if err := os.WriteFile(first+".fake", facts, 0o644); err != nil {
		t.Fatal(err)
	}
	for round := range 2 { // taken off, and added again at once
		added, err := a.bigs.AddFile(ctx, first, true)
		if err != nil || added.ID == "" {
			t.Fatalf("%+v %v", added, err)
		}
		id := added.ID
		spec, ok := a.engines.Spec(id)
		if !ok || !spec.Installed || spec.SSD == nil || spec.Port == 0 || spec.MaxContext < spec.Context {
			t.Fatalf("its engine: %+v", spec)
		}
		// Something else answers on its port as it starts, just like a server of its kind.
		var asked atomic.Int32
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", spec.Port))
		if err != nil {
			t.Fatal(err)
		}
		other := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v1/") {
				asked.Add(1)
			}
			fmt.Fprintln(w, `{"status":"ok"}`)
		})}
		go func() { _ = other.Serve(ln) }()
		s := newTalk()
		final := talk(ctx, a, id, "hello", "", s)
		other.Close()
		if final.Type != "done" || s.words.String() == "" || asked.Load() != 0 {
			t.Fatalf("round %d: %+v, %q, the other server was asked %d times: %q", round, final, s.words.String(), asked.Load(), s.lines())
		}
		if rows := a.bigs.Rows(); len(rows) != 1 || !rows[0].Engine || !rows[0].Own {
			t.Errorf("its row: %+v", rows)
		}
		read := filepath.Join(p.caches(), "prompts", ssdStem(first))
		if err := os.MkdirAll(read, 0o755); err != nil {
			t.Fatal(err)
		}
		if gone, err := a.bigs.Remove(id); err != nil || !gone.Own {
			t.Fatalf("%+v %v", gone, err)
		}
		if left := leftOver(p); len(left) > 0 || fileExists(read) || !fileExists(first) {
			t.Errorf("round %d: running %q, what it had read %v, the file itself %v", round, left, fileExists(read), fileExists(first))
		}
		if _, ok := a.engines.Spec(id); ok {
			t.Error("it's still in the list")
		}
	}
	soon(t, "its folder to go", func() bool { left, _ := os.ReadDir(filepath.Join(p.root, "run")); return len(left) == 0 })
}
