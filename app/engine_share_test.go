package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// An engine's Shared switch (Dec 19 2026, the user's ask, after FX1's Qwen4, read from its SSD,
// was in no list of the network's): it shares the engine over what engines.json says, which stays
// as it is, and by name only until that's switched off too.
func TestSharingAnEngineWithItsSwitch(t *testing.T) {
	model := filepath.Join(t.TempDir(), "Qwen4-35B-A3B-UD-Q4_K_XL.gguf")
	if err := os.WriteFile(model, make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _, _ := lendingApp(t, func(s *EngineSpec) { s.ModelPaths = []string{model} })
	file := filepath.Join(a.dataDir, "engines.json")
	before, _ := os.ReadFile(file)
	yes, no := true, false
	offered := func() (ModelInfo, bool) {
		lent := a.node.lentModels()
		i := slices.IndexFunc(lent, func(m ModelInfo) bool { return m.Name == "fake" })
		if i < 0 {
			return ModelInfo{}, false
		}
		return lent[i], true
	}
	settings := func() string {
		b, _ := os.ReadFile(filepath.Join(a.dataDir, "engine-settings.json"))
		return strings.Join(strings.Fields(string(b)), "")
	}
	set := func(lend, byName *bool) EngineView {
		t.Helper()
		v, err := a.engines.SetLend("fake", lend, byName)
		if err != nil {
			t.Fatal(err)
		}
		if after, _ := os.ReadFile(file); string(after) != string(before) {
			t.Fatal("engines.json was rewritten")
		}
		return v
	}

	if m, ok := offered(); ok {
		t.Fatalf("not shared, yet the network is offered %+v", m)
	}
	if v := a.engines.Views()[0]; v.Lend || !v.ByNameOnly || v.Pair {
		t.Fatalf("before: %+v", v)
	}
	if v := set(&yes, nil); !v.Lend || !v.ByNameOnly {
		t.Fatalf("shared: %+v", v)
	}
	if m, ok := offered(); !ok || !m.ByNameOnly || !m.Engine || m.ParamsB != 35 || m.ParamSize != "35B" {
		t.Fatalf("the network is offered %+v %v, want it by name only, at the 35B its file's name gives", m, ok)
	}
	if id, ok := a.engines.LentID("fake"); !ok || id != "fake" {
		t.Fatal("a step that names it finds no engine")
	}
	if got := settings(); got != `{"fake":{"lend":true}}` {
		t.Fatalf("settings: %s", got)
	}

	// Any chat of the network's may have it, and that stays with it when it's kept back and shared again.
	if v := set(nil, &no); !v.Lend || v.ByNameOnly {
		t.Fatalf("not only by name: %+v", v)
	}
	if m, ok := offered(); !ok || m.ByNameOnly {
		t.Fatalf("the network is offered %+v %v", m, ok)
	}
	if v := set(&no, nil); v.Lend {
		t.Fatalf("kept back: %+v", v)
	}
	if m, ok := offered(); ok {
		t.Fatalf("kept back, yet the network is offered %+v", m)
	}
	if _, ok := a.engines.LentID("fake"); ok {
		t.Fatal("kept back, yet a step that names it finds it")
	}
	if v := set(&yes, nil); !v.Lend || v.ByNameOnly {
		t.Fatalf("shared again: %+v", v)
	}

	// It's kept beside the window set by hand, and over a restart.
	if _, err := a.engines.SetContext("fake", 65536); err != nil {
		t.Fatal(err)
	}
	if got := settings(); got != `{"fake":{"context":65536,"lend":true,"by_name_only":false}}` {
		t.Fatalf("settings with the window: %s", got)
	}
	if v := NewEngineManager(a, a.dataDir).Views()[0]; !v.Lend || v.ByNameOnly || v.Context != 65536 {
		t.Fatalf("after a restart: %+v", v)
	}
	if v, err := a.engines.SetContext("fake", 32768); err != nil || !v.Lend || v.ByNameOnly {
		t.Fatalf("the window back, and it's %+v %v", v, err)
	}
	set(&no, &yes)
	if got := settings(); got != `{}` {
		t.Fatalf("settings that say what engines.json does: %s", got)
	}

	if _, err := a.engines.SetLend("nope", &yes, nil); err == nil {
		t.Error("an unknown engine shared")
	}
}

// engines.json's own "lend" goes on counting, and the switch turns it off without touching the file.
func TestTheSwitchGoesOverWhatEnginesJSONLends(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		what         string
		byNameInFile bool
	}{{"lent to any step", false}, {"lent by name only", true}} {
		a, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend, s.ByNameOnly = true, c.byNameInFile })
		if v := a.engines.Views()[0]; !v.Lend || v.ByNameOnly != c.byNameInFile {
			t.Fatalf("%s: %+v", c.what, v)
		}
		v, err := a.engines.SetLend("fake", &no, nil)
		if err != nil || v.Lend || len(a.engines.Lent()) != 0 {
			t.Fatalf("%s, switched off: %+v %v, still offered: %v", c.what, v, err, names(a.engines.Lent()))
		}
		if v, err = a.engines.SetLend("fake", &yes, nil); err != nil || !v.Lend || v.ByNameOnly != c.byNameInFile {
			t.Fatalf("%s, back on: %+v %v", c.what, v, err)
		}
		flip := !c.byNameInFile
		if v, err = a.engines.SetLend("fake", nil, &flip); err != nil || v.ByNameOnly != flip || a.engines.Lent()[0].ByNameOnly != flip {
			t.Fatalf("%s, by name %v: %+v %v", c.what, flip, v, err)
		}
	}
}

// A cable pair's engine is shared where the pair is set up, not here.
func TestAPairsEngineIsSharedUnderCablePairs(t *testing.T) {
	a, _, _ := lendingApp(t, nil)
	a.engines.mu.Lock()
	e, _ := a.engines.getLocked("fake")
	e.spec.Pair = &PairLink{Peer: "b", PeerName: "FX1", Share: 40}
	a.engines.mu.Unlock()
	yes := true
	if _, err := a.engines.SetLend("fake", &yes, nil); err == nil || !strings.Contains(err.Error(), "Cable pairs") {
		t.Fatalf("a pair's engine: %v", err)
	}
}

func TestTheSharedSwitchsRoute(t *testing.T) {
	a, _, _ := lendingApp(t, nil)
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	post := func(id, body string) (int, EngineView) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/engines/"+id+"/settings", strings.NewReader(body))
		req.Header.Set("X-Chimera", "1")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var v EngineView
		_ = json.NewDecoder(res.Body).Decode(&v)
		return res.StatusCode, v
	}
	if code, v := post("fake", `{"lend": true}`); code != 200 || !v.Lend || !v.ByNameOnly {
		t.Fatalf("shared: %d %+v", code, v)
	}
	if code, v := post("fake", `{"by_name_only": false}`); code != 200 || !v.Lend || v.ByNameOnly {
		t.Fatalf("not only by name: %d %+v", code, v)
	}
	if code, v := post("fake", `{"context": 65536}`); code != 200 || v.Context != 65536 || !v.Lend {
		t.Fatalf("the window: %d %+v", code, v)
	}
	if code, v := post("fake", `{"lend": false}`); code != 200 || v.Lend {
		t.Fatalf("kept back: %d %+v", code, v)
	}
	for _, bad := range []string{`{}`, `{"context": 65536, "lend": true}`, `{"lend": "yes"}`, `{"context": -1}`} {
		if code, _ := post("fake", bad); code != 400 {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
	if code, _ := post("nope", `{"lend": true}`); code != 400 {
		t.Errorf("an unknown engine: %d", code)
	}
}

// The two pages' switches (testdata/web_engine_share_test.js, run with Node).
func TestThePageSharesAnEngine(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_engine_share_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
