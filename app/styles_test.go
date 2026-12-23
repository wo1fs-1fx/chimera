package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// writeStyleRound puts a made-up round in a data folder's styles/: round.json and a page a style.
func writeStyleRound(t *testing.T, dataDir, round string, ids ...string) {
	t.Helper()
	dir := filepath.Join(dataDir, "styles", round)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := StyleRound{Name: strings.ToUpper(round[:1]) + strings.ReplaceAll(round[1:], "-", " "), About: "Pick one.",
		Parts: []StylePart{{"colours", "Colours"}, {"buttons", "Buttons"}, {"cards", "Cards"}}}
	for _, id := range ids {
		r.Styles = append(r.Styles, StyleInfo{ID: id, Name: id, Description: "The " + id + " look.", File: id + ".html"})
		if err := os.WriteFile(filepath.Join(dir, id+".html"), []byte("<!doctype html><title>"+id+"</title><p>"+id+"</p>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := json.Marshal(r)
	if err := os.WriteFile(filepath.Join(dir, "round.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Rounds come in their order, with only the styles a round lists as its own pages; a page
// is only ever one of those, a plain file.
func TestStyleRoundsAndTheirPages(t *testing.T) {
	data := t.TempDir()
	writeStyleRound(t, data, "round-10", "late")
	writeStyleRound(t, data, "round-2", "mid")
	writeStyleRound(t, data, "round-1", "graphite", "ember")
	// A listed style whose file isn't its own page, and one whose id isn't plain, are left out.
	b, _ := os.ReadFile(filepath.Join(data, "styles", "round-1", "round.json"))
	var r StyleRound
	_ = json.Unmarshal(b, &r)
	r.Styles = append(r.Styles, StyleInfo{ID: "sneaky", Name: "sneaky", File: "../../config.json"}, StyleInfo{ID: "../up", Name: "up", File: "../up.html"})
	b, _ = json.Marshal(r)
	_ = os.WriteFile(filepath.Join(data, "styles", "round-1", "round.json"), b, 0o644)
	_ = os.MkdirAll(filepath.Join(data, "styles", "Not A Round"), 0o755)
	s := NewStyleStore(data)
	rounds := s.Rounds()
	var got []string
	for _, x := range rounds {
		got = append(got, x.ID)
	}
	if strings.Join(got, ",") != "round-1,round-2,round-10" || len(rounds[0].Styles) != 2 || rounds[0].Name != "Round 1" || len(rounds[0].Parts) != 3 {
		t.Fatalf("rounds %v, the first %+v", got, rounds[0])
	}
	if p, err := s.Page("round-1", "ember"); err != nil || !strings.Contains(string(p), "<p>ember</p>") {
		t.Fatalf("a page: %q %v", p, err)
	}
	for _, c := range [][2]string{{"round-1", "sneaky"}, {"round-1", "../up"}, {"round-1", "mid"}, {"..", "graphite"}, {"round-3", "graphite"}} {
		if _, err := s.Page(c[0], c[1]); err == nil {
			t.Errorf("%s/%s was served", c[0], c[1])
		}
	}
	// A page swapped for a link isn't followed.
	ember := filepath.Join(data, "styles", "round-1", "ember.html")
	_ = os.Remove(ember)
	_ = os.Symlink(filepath.Join(data, "config.json"), ember)
	if _, err := s.Page("round-1", "ember"); err == nil {
		t.Fatal("a link was followed")
	}
}

// Grades keep stars, a note and the parts liked or not; nothing left removes the grade;
// a side by side keeps which was better.
func TestGradingStyles(t *testing.T) {
	data := t.TempDir()
	writeStyleRound(t, data, "round-1", "graphite", "ember", "chrome")
	s := NewStyleStore(data)
	g, err := s.Grade("round-1", "ember", StyleGrade{Stars: 4, Note: "  Warm, but the buttons glow too much. ", Parts: map[string]int{"colours": 1, "buttons": -1, "cards": 0}})
	if err != nil || g.Stars != 4 || g.Note != "Warm, but the buttons glow too much." || len(g.Parts) != 2 || g.Parts["colours"] != 1 || g.Parts["buttons"] != -1 || g.At.IsZero() {
		t.Fatalf("graded %+v %v", g, err)
	}
	for _, bad := range []StyleGrade{{Stars: 6}, {Stars: -1}, {Parts: map[string]int{"fonts": 1}}, {Parts: map[string]int{"cards": 2}}, {Note: strings.Repeat("x", styleNoteMax+1)}} {
		if _, err := s.Grade("round-1", "ember", bad); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
	if _, err := s.Grade("round-1", "nope", StyleGrade{Stars: 3}); err == nil {
		t.Fatal("a style that isn't there was graded")
	}
	if err := s.Compare("round-1", "ember", "chrome", "a"); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][3]string{{"ember", "ember", "a"}, {"ember", "nope", "a"}, {"ember", "chrome", "left"}} {
		if err := s.Compare("round-1", c[0], c[1], c[2]); err == nil {
			t.Errorf("%v was kept", c)
		}
	}
	all := s.Grades()
	if all.Grades["round-1/ember"].Stars != 4 || len(all.Pairs) != 1 || all.Pairs[0].Winner != "a" || all.Pairs[0].B != "chrome" {
		t.Fatalf("kept %+v", all)
	}
	if _, err := s.Grade("round-1", "ember", StyleGrade{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Grades().Grades["round-1/ember"]; ok {
		t.Fatal("an empty grade was kept")
	}
}

// The routes: the rounds with their grades, a grade, a side by side, and a style's page
// served sandboxed, nothing else.
func TestStyleRoutes(t *testing.T) {
	a, _ := engineApp(t, nil)
	writeStyleRound(t, a.dataDir, "round-1", "graphite", "neon")
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	if code, b := notesCall(t, srv, "PUT", "/api/styles/round-1/neon", map[string]any{"stars": 5, "note": "Love it", "parts": map[string]int{"cards": 1}}); code != 200 || !strings.Contains(string(b), `"stars":5`) {
		t.Fatalf("grade: %d %s", code, b)
	}
	if code, b := notesCall(t, srv, "PUT", "/api/styles/round-1/neon", map[string]any{"stars": 9}); code != 400 || !strings.Contains(string(b), "stars go from 1 to 5") {
		t.Fatalf("a bad grade: %d %s", code, b)
	}
	if code, b := notesCall(t, srv, "POST", "/api/styles/round-1/compare", map[string]any{"a": "graphite", "b": "neon", "winner": "b"}); code != 200 {
		t.Fatalf("compare: %d %s", code, b)
	}
	code, b := notesCall(t, srv, "GET", "/api/styles", nil)
	var got struct {
		Rounds []StyleRound          `json:"rounds"`
		Grades map[string]StyleGrade `json:"grades"`
		Pairs  []StylePair           `json:"pairs"`
	}
	if code != 200 || json.Unmarshal(b, &got) != nil || len(got.Rounds) != 1 || len(got.Rounds[0].Styles) != 2 || got.Grades["round-1/neon"].Note != "Love it" || len(got.Pairs) != 1 {
		t.Fatalf("the list: %d %s", code, b)
	}
	res, err := http.Get(srv.URL + "/styles/round-1/neon.html")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Security-Policy"), "sandbox allow-scripts") || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("a page: %d %v", res.StatusCode, res.Header)
	}
	for _, p := range []string{"/styles/round-1/neon", "/styles/round-1/round.json", "/styles/round-1/ember.html", "/styles/round-2/neon.html", "/styles/round-1/..%2Fround.json"} {
		res, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 404 {
			t.Errorf("%s gave %d", p, res.StatusCode)
		}
	}
	if code, b := notesCall(t, srv, "GET", "/api/styles", nil); code != 200 || strings.Contains(string(b), `"rounds":null`) {
		t.Fatalf("again: %d %s", code, b)
	}
}

// Closing a style open large as its note is being typed (testdata/web_styles_test.js, with Node).
func TestClosingAStyleSavesTheNoteBeingTyped(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_styles_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
