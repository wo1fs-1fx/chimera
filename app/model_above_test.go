package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// What a message asks of a model's surface. Only one that says that and nothing else is taken at its word (sure).
func TestWhatAMessageAsksOfASurface(t *testing.T) {
	for text, want := range map[string]string{ // thing | stuff | how sure, "": it's about something else
		"make the statue marble":                                        "statue|marble|sure",
		"Make the gate rusty iron!":                                     "gate|rusty iron|sure",
		"Can you make the statue out of white marble please?":           "statue|white marble|sure",
		"turn it into bronze":                                           "|bronze|sure",
		"ok now make the statue black granite":                          "statue|black granite|sure",
		"change the material of the gate to old oak":                    "gate|old oak|sure",
		"change the statue's material to green marble with white veins": "statue|green marble with white veins|sure",
		"cover the chest in leather":                                    "chest|leather|sure",
		"the statue should be bronze":                                   "statue|bronze|sure",
		"I'd like the gate in dark rusty iron":                          "gate|dark rusty iron|sure",
		"how about the statue in jade?":                                 "statue|jade|sure",
		"give the statue a polished marble finish":                      "statue|polished marble|sure",
		"make it look like it's made of ice":                            "|ice|sure",
		"make the whole statue solid gold":                              "whole statue|gold|sure",
		"make the old oak door iron":                                    "old oak door|iron|sure",
		"make the vase glass":                                           "vase|glass|sure",
		"make it black":                                                 "|black|sure, only how it looks",
		"paint the statue dark blue":                                    "statue|dark blue|sure, only how it looks",
		"put the old one back":                                          "back|",
		"undo that":                                                     "back|",
		"put the statue back how it was":                                "back|statue",
		"I liked the old one better":                                    "back|",
		"I think that one would look great in old bronze":               "|old bronze|perhaps",
		"make the marble statue taller":                                 "|marble|perhaps",
		"make the statue hold a sword of iron":                          "|iron|perhaps",
		"make the statue marble and add a fountain":                     "",
		"make the title of the page gold":                               "title of the page|gold|sure", // no model is called that (whichModel)
		"what is marble made of?":                                       "",
		"make the gate open when I press E":                             "",
		"turn the statue into a dragon":                                 "",
		"make the statue bigger":                                        "",
		"make the sword glow":                                           "",
		"write me a story about an iron gate":                           "",
		"make it darker":                                                "",
		"":                                                              "",
	} {
		a, ok := readSurfaceAsk(text)
		got := ""
		switch {
		case !ok:
		case a.back:
			got = "back|" + a.thing
		default:
			got = a.thing + "|" + a.of + "|" + map[bool]string{true: "sure", false: "perhaps"}[a.sure] + map[bool]string{true: ", only how it looks"}[a.tint]
		}
		if got != want {
			t.Errorf("%q is read as %q, and should be %q", text, got, want)
		}
	}
}

// Which of a chat's models a message means.
func TestWhichModelIsMeant(t *testing.T) {
	models := []chatModel{{name: "statue-goddess", words: "a goddess in marble"}, {name: "statue-prophet"}, {name: "iron-gate_textured", words: "make a gate for the garden"}, {name: "crate", last: true}}
	one := func(ms []chatModel, thing string) string {
		m, several, part := whichModel(ms, thing)
		switch {
		case m != nil:
			return m.name
		case part != nil:
			return "part of " + part.name
		}
		return strings.Join(several, "/")
	}
	for thing, want := range map[string]string{"": "crate", "model": "crate", "goddess": "statue-goddess", "prophet statue": "statue-prophet", "marble statue of the goddess": "statue-goddess", "statue": "statue-goddess/statue-prophet",
		"garden gate": "iron-gate_textured", "gates": "iron-gate_textured", "old rusty gate": "iron-gate_textured", "dragon": "", "statue's sword": ""} {
		if got := one(models, thing); got != want {
			t.Errorf("%q is %q, and should be %q", thing, got, want)
		}
	}
	alone := func(name string) []chatModel { return []chatModel{{name: name, last: true}} }
	for _, c := range [][3]string{{"IMG_2041_textured", "statue", "IMG_2041_textured"}, {"knight", "sword", "part of knight"}, {"knight", "title of the page", ""}, {"a1b2c3d4", "gate", "a1b2c3d4"}} {
		if got := one(alone(c[0]), c[1]); got != c[2] {
			t.Errorf("with %s alone, %q is %q, and should be %q", c[0], c[1], got, c[2])
		}
	}
	two := []chatModel{{name: "cup", last: true}, {name: "jug", last: true}}
	if got := one(two, ""); got != "cup/jug" {
		t.Errorf("of two on the last reply: %q", got)
	}
}

// A whole chat: "make the statue white marble" changes the very model that's there, in the chat's folder too, without asking
// the chat's model, and "put the old one back" gives the old one back, byte for byte.
func TestMakeTheStatueMarble(t *testing.T) {
	var asked atomic.Int32
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"0.40.1"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion"],"model_info":{"qwen3.context_length":40960,"general.parameter_count":14800000000}}`)
		case "/api/ps":
			io.WriteString(w, `{"models":[]}`)
		case "/api/chat":
			var req struct{ Stream bool }
			json.NewDecoder(r.Body).Decode(&req)
			if req.Stream {
				asked.Add(1)
			}
			io.WriteString(w, `{"message":{"role":"assistant","content":"{\"use\": false}"},"done":true,"eval_count":3}`+"\n")
		default:
			io.WriteString(w, `{}`)
		}
	}))
	defer ollama.Close()
	t.Setenv("HOME", t.TempDir())
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, ollama.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()

	statue := testMesh(t, []testPart{{tris: ball(vec3{0, 1, 0}, 1, 10)}}, false)
	folder := t.TempDir()
	os.MkdirAll(filepath.Join(folder, "assets"), 0o755)
	inFolder := filepath.Join(folder, "assets", "statue.glb")
	os.WriteFile(inFolder, statue, 0o644)
	os.WriteFile(filepath.Join(folder, "garden.html"), []byte(`<script>load("assets/statue.glb")</script>`), 0o644)
	now := time.Now()
	sess := a.sessions.New()
	sess.Title, sess.Folder = "Garden", folder
	sess.Messages = []SessionMessage{{Role: "user", Content: "a garden with a statue", At: now}, {Role: "assistant", Content: "Here it is.", At: now}}
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	f, _ := a.sessions.SaveFile(sess.ID, "statue.glb", "model/gltf-binary", statue)
	f.Path = "assets/statue.glb"
	a.sessions.Update(sess.ID, func(s *Session) { s.Messages[1].Files, s.Messages[1].Plugin = []SessionFile{f}, "makes-things" })
	c := testCoat(t, color.NRGBA{220, 218, 214, 255}, false)
	white := stuffNamed("white marble")
	keep := func(words string) {
		s := stuffNamed(words)
		a.keepCoat(s, assetMade{assetAsk: assetAsk{Name: "coat", Kind: kindWall, Look: s.surfaceAsked(), Size: 2.2}, Data: c.Colour, MIME: "image/jpeg", Also: []assetFile{{reliefEnd, c.Relief}, {roughEnd, c.Rough}}})
	}
	keep("white marble")
	a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "statue", Kind: kindObject, Look: "a statue", Size: 2}, Data: statue, MIME: "model/gltf-binary"})

	say := func(model, text string) SessionMessage {
		t.Helper()
		gen, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: text, Model: model, Here: true})
		if err != nil {
			t.Fatal(err)
		}
		events, ch := gen.Subscribe()
		for range events {
		}
		if ch != nil {
			for range ch {
			}
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(sess.ID)
		return s.Messages[len(s.Messages)-1]
	}
	lies := func() []byte { b, _ := os.ReadFile(inFolder); return b }
	file := func(m SessionMessage) []byte {
		if len(m.Files) != 1 {
			t.Fatalf("%d files on the reply: %+v", len(m.Files), m)
		}
		b, _ := os.ReadFile(a.sessions.FilePath(sess.ID, m.Files[0].ID))
		return b
	}

	m := say("qwen3:14b", "Make the statue white marble")
	if m.Status != "" || m.Plugin != surfacePlugin || !strings.Contains(m.Content, "The statue is white marble now.") || !strings.Contains(m.Content, "“put the old one back”") || !strings.Contains(m.Content, "garden.html shows it the next time it's opened") {
		t.Fatalf("%q %q %q", m.Status, m.Error, m.Content)
	}
	marble := lies()
	if coveredWith(marble) != white.words || string(file(m)) != string(marble) || m.Files[0].Path != "assets/statue.glb" || m.Files[0].Name != "statue.glb" || asked.Load() != 0 {
		t.Errorf("the folder has one of %q, the reply another: %v; the chat's model was asked %d times", coveredWith(marble), string(file(m)) != string(marble), asked.Load())
	}
	if s := m.Surface; s == nil || s.Of != "white marble" || s.Old != f.ID || s.Path != "assets/statue.glb" {
		t.Errorf("kept of it: %+v", m.Surface)
	}
	if items := a.shelf.List(); len(items) != 3 || items[0].Of != "white marble" || items[0].Look != "a statue, all of white marble" {
		t.Errorf("on the shelf: %+v", items)
	}

	// "black" alone, of a statue that's marble, is black marble; which isn't there, nor a tool that could make it
	if m = say("", "make it black"); m.Status != "error" || !strings.Contains(m.Error, "There's no black marble kept here yet, and no tool that could make it is online") || string(lies()) != string(marble) {
		t.Errorf("%q %q", m.Status, m.Error)
	}
	keep("black marble") // "it" is still the statue, though the reply before has nothing on it
	if m = say("qwen3:14b", "make it black"); m.Status != "" || coveredWith(lies()) != "black marble" || m.Surface.Was != "white marble" {
		t.Errorf("%q %q, of %q", m.Error, m.Content, coveredWith(lies()))
	}
	if m = say("qwen3:14b", "Put the old one back please"); m.Status != "" || string(lies()) != string(marble) || !strings.Contains(m.Content, "The statue is as it was before.") {
		t.Errorf("back: %q %q, of %q", m.Error, m.Content, coveredWith(lies()))
	}
	if m = say("qwen3:14b", "make the statue white marble"); m.Status != "" || !strings.Contains(m.Content, "The statue is white marble already, so it stays as it is.") || string(lies()) != string(marble) || m.Surface != nil {
		t.Errorf("already: %q %q", m.Error, m.Content)
	}
	// asked again it goes back one more, to the painted one, and before that there's none
	if m = say("qwen3:14b", "put the old one back"); m.Status != "" || string(lies()) != string(statue) || string(file(m)) != string(statue) {
		t.Errorf("back once more: %q %q, of %q", m.Error, m.Content, coveredWith(lies()))
	}
	if m = say("qwen3:14b", "put the old one back"); m.Status != "" || !strings.Contains(m.Content, "The statue is as it was at first: there's none before it.") || string(lies()) != string(statue) {
		t.Errorf("back past the first: %q %q", m.Error, m.Content)
	}
	say("qwen3:14b", "make it white marble")
	say("qwen3:14b", "make it black marble")
	if m = say("qwen3:14b", "put the original one back"); m.Status != "" || string(lies()) != string(statue) || asked.Load() != 0 {
		t.Errorf("the original: %q %q, of %q; the chat's model was asked %d times", m.Error, m.Content, coveredWith(lies()), asked.Load())
	}
	if m = say("qwen3:14b", "make it white marble"); coveredWith(lies()) != "white marble" {
		t.Errorf("and marble again: %q %q", m.Error, m.Content)
	}
	marble = lies()
	if m = say("qwen3:14b", "make the statue glass"); m.Status != "" || !strings.Contains(m.Content, "Light goes through glass") || string(lies()) != string(marble) || m.Surface != nil {
		t.Errorf("glass: %q %q", m.Error, m.Content)
	}

	// What isn't about it goes to the chat's model as ever.
	for i, text := range []string{"make the statue marble and add a fountain", "what is marble made of?", "make the title gold"} {
		before := asked.Load()
		if m = say("qwen3:14b", text); asked.Load() != before+1 || m.Plugin != "" {
			t.Errorf("%d: %q was taken for it: %q", i, text, m.Content)
		}
	}
	if string(lies()) != string(marble) {
		t.Error("the statue changed")
	}
}

// A model is called what it is, not what its file is called.
func TestAModelIsCalledWhatItIs(t *testing.T) {
	for file, want := range map[string]string{"statue": "statue", "statue-headless_mesh": "statue headless", "churchyard-oak_textured": "churchyard oak", "a_small_orange_toy_robot_514848371_textured": "small orange toy robot", "an-iron-gate": "iron gate",
		"IMG_2041": "model", "Screenshot_2026-11-30_at_3_53_53_AM_textured": "model", "an_old_wooden_lighthouse_on_a_cliff_by_night_1234567_textured": "model", "3f9a2c11_textured": "model", "bed": "bed", "face": "face", "": "model"} {
		if got := spoken(file); got != want {
			t.Errorf("%s is called %q, and should be %q", file, got, want)
		}
	}
	if got := fmt.Sprint(spokenOf([]string{"cup_textured", "jug_textured"}), spokenOf([]string{"IMG_1", "IMG_2"})); got != "[cup jug] [IMG_1 IMG_2]" {
		t.Error(got)
	}
	// "bed" is a name: a lamp isn't it
	if one, _, part := whichModel([]chatModel{{name: "bed", last: true}}, "lamp"); one != nil || part == nil {
		t.Errorf("a lamp is taken for the bed: %+v %+v", one, part)
	}
	if one, _, _ := whichModel([]chatModel{{name: "IMG_2041_textured", last: true}}, "statue"); one == nil {
		t.Error("a statue in a file with no name isn't found")
	}
}

// Somebody who names a part is told that the model is one piece; of two that could be meant, which one is asked.
func TestAPartOfAModelIsntChanged(t *testing.T) {
	a, _ := engineApp(t, nil)
	knight := SessionMessage{Role: "assistant", Files: []SessionFile{{ID: "x", Name: "knight.glb"}}}
	job := a.gens.coverAsked(context.Background(), &Session{Messages: []SessionMessage{knight}}, chatReq{}, "make the sword gold")
	if job == nil || !strings.Contains(job.why, "The model here is the knight. It's one piece, so it can only be gold all over. If that's what you'd like, say “make it gold”.") {
		t.Errorf("a part: %+v", job)
	}
	lamp := SessionMessage{Role: "assistant", Files: []SessionFile{{ID: "x", Name: "an_old_brass_lamp_with_a_green_glass_shade_12345_textured.glb"}}}
	if job := a.gens.coverAsked(context.Background(), &Session{Messages: []SessionMessage{lamp}}, chatReq{}, "make the cord gold"); job == nil || !strings.HasPrefix(job.why, "The model here is one piece, so it can only be gold all over.") {
		t.Errorf("a part of one with half a sentence for a name: %+v", job)
	}
	// and then says what was suggested
	user, ours := func(s string) SessionMessage { return SessionMessage{Role: "user", Content: s} }, func(s string) SessionMessage {
		return SessionMessage{Role: "assistant", Content: s, Plugin: surfacePlugin}
	}
	if job = a.gens.coverAsked(context.Background(), &Session{Messages: []SessionMessage{knight, user("make the sword gold"), ours(job.why), user("make it gold"), {Role: "assistant", Status: "pending"}}}, chatReq{}, "make it gold"); job == nil || job.why != "" || job.model.name != "knight" {
		t.Errorf("what was suggested isn't taken: %+v", job)
	}
	two := SessionMessage{Role: "assistant", Files: []SessionFile{{ID: "x", Name: "cup.glb"}, {ID: "y", Name: "jug.glb"}}}
	job = a.gens.coverAsked(context.Background(), &Session{Messages: []SessionMessage{two}}, chatReq{}, "make it gold")
	if job == nil || fmt.Sprint(job.several) != "[cup jug]" {
		t.Errorf("two: %+v", job)
	}
	if said, err := a.gens.cover(context.Background(), nil, chatReq{}, job); err != nil || said != "Which one do you mean: cup or jug?" {
		t.Errorf("%q %v", said, err)
	}
	for text, want := range map[string]string{"The jug": "jug", "the cup, please": "cup", "I mean the jug.": "jug", "both": "", "a jug of milk": "", "neither": ""} {
		job = a.gens.coverAsked(context.Background(), &Session{Messages: []SessionMessage{two, user("make it gold"), ours("Which one do you mean: cup or jug?"), user(text)}}, chatReq{}, text)
		got := ""
		if job != nil {
			got = job.model.name
		}
		if got != want || job != nil && (job.ask.of != "gold" || job.why != "") {
			t.Errorf("%q is taken for %q, and should be for %q: %+v", text, got, want, job)
		}
	}
	if job = a.gens.coverAsked(context.Background(), &Session{Messages: []SessionMessage{two, user("Two of them"), {Role: "assistant", Content: "Which one do you mean: cup or jug?"}, user("the jug")}}, chatReq{}, "the jug"); job != nil {
		t.Errorf("an answer to somebody else's question: %+v", job)
	}
	if job = a.gens.coverAsked(context.Background(), &Session{Messages: []SessionMessage{{Role: "assistant", Content: "Hello."}}}, chatReq{}, "make it gold"); job != nil {
		t.Errorf("with no model in the chat: %+v", job)
	}
}

// What puts the old one back counts the changes, so it never goes round between two that gave the same file, and "the
// original" is the first, with nothing before it.
func TestPuttingBackGoesBackToTheFirst(t *testing.T) {
	made := func(file, old, of string) SessionMessage {
		return SessionMessage{Role: "assistant", Plugin: surfacePlugin, Surface: &SurfaceChange{File: file, Old: old, Name: "statue", Of: of}}
	}
	sess := &Session{Messages: []SessionMessage{made("m", "painted", "marble"), made("o", "m", "oak"), made("m2", "o", "marble")}}
	for i, want := range []string{"o", "m", "painted", ""} {
		job := coverToUndo(sess, surfaceAsk{back: true})
		if job == nil || (job.undo == nil) != (want == "") || job.undo != nil && job.undo.Old != want {
			t.Fatalf("%d: %+v, and should go to %q", i, job, want)
		}
		if want != "" {
			sess.Messages = append(sess.Messages, made(want+"-again", job.undo.File, ""))
		}
	}
	sess.Messages = sess.Messages[:3]
	job := coverToUndo(sess, surfaceAsk{back: true, first: true})
	if job == nil || job.undo == nil || job.undo.Old != "painted" || job.undo.File != "m2" || !job.undo.First {
		t.Fatalf("the original: %+v", job)
	}
	back := made("p", "m2", "")
	back.Surface.First = true
	sess.Messages = append(sess.Messages, back)
	if job = coverToUndo(sess, surfaceAsk{back: true}); job == nil || job.undo != nil || !strings.Contains(job.why, "as it was at first") {
		t.Errorf("before the first: %+v", job)
	}
	sess.Messages = append(sess.Messages, made("i", "p", "iron"))
	if job = coverToUndo(sess, surfaceAsk{back: true, first: true}); job == nil || job.undo == nil || job.undo.Old != "p" {
		t.Errorf("a new beginning: %+v", job)
	}
}

// Nothing is written over before the old model is kept, and a Stop until then leaves it as it was.
func TestAModelIsKeptBeforeItsWrittenOver(t *testing.T) {
	a, _ := engineApp(t, nil)
	folder := t.TempDir()
	statue := testMesh(t, []testPart{{tris: ball(vec3{0, 1, 0}, 1, 10)}}, false)
	at := filepath.Join(folder, "statue.glb")
	os.WriteFile(at, statue, 0o644)
	sess := a.sessions.New()
	sess.Folder = folder
	a.sessions.Save(sess)
	c := testCoat(t, color.NRGBA{120, 70, 40, 255}, false)
	s := stuffNamed("oak")
	a.keepCoat(s, assetMade{assetAsk: assetAsk{Name: "oak", Kind: kindWall, Look: s.surfaceAsked(), Size: 1.2}, Data: c.Colour, MIME: "image/jpeg", Also: []assetFile{{reliefEnd, c.Relief}, {roughEnd, c.Rough}}})
	job := &aCoverJob{ask: surfaceAsk{of: "oak"}, model: chatModel{name: "statue", rel: "statue.glb"}}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := a.gens.cover(ctx, &generation{sessionID: sess.ID}, chatReq{}, job); err == nil {
		t.Error("stopped, and it went on")
	}
	if b, _ := os.ReadFile(at); string(b) != string(statue) {
		t.Error("stopped, and the statue is changed")
	}
	kept := filepath.Dir(a.sessions.FilePath(sess.ID, "x"))
	os.RemoveAll(kept)
	os.MkdirAll(filepath.Dir(kept), 0o755)
	os.WriteFile(kept, nil, 0o644) // nothing can be kept there
	if _, err := a.gens.cover(context.Background(), &generation{sessionID: sess.ID}, chatReq{}, job); err == nil {
		t.Error("the old one couldn't be kept, and nobody said so")
	}
	if b, _ := os.ReadFile(at); string(b) != string(statue) {
		t.Error("the old one couldn't be kept, and was written over")
	}
}
