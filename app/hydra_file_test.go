package main

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

// One text file for any model, Hydra being on (hydra_file.go).

// aFile readies a file with these bytes to go with a message, as the page's uploads are.
func aFile(t *testing.T, a *App, name, words string) chatAttachment {
	t.Helper()
	full := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(full, []byte(words), 0o644); err != nil {
		t.Fatal(err)
	}
	at, err := a.uploadOf(full)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

// saidWith is what each message of a request says, the system's left out.
func saidWith(req map[string]any) (out []string) {
	ms, _ := req["messages"].([]any)
	for _, m := range ms {
		if m, _ := m.(map[string]any); m["role"] != "system" {
			s, _ := m["content"].(string)
			out = append(out, s)
		}
	}
	return out
}

// A model without tools gets the file's words with the message, in the place an engine has them, and gets the very same on
// every later turn, also without Hydra, and when the reply is written again.
func TestATextFileGoesToAnyModel(t *testing.T) {
	a, o := switchApp(t)
	story := "The lamp on the shelf had been dark for years.\n\nThen Sam found the switch.\n"
	o.next(toolsSay("It's about a lamp."))
	gen := hydraSends(t, a, chatReq{Message: "What is it about?", Model: "plain:30b", NoWeb: true, Attachments: []chatAttachment{aFile(t, a, "story.md", story)}})
	s, _ := a.sessions.Get(gen.sessionID)
	first, _, _ := o.got()
	if len(first) != 1 || s.Messages[1].Content != "It's about a lamp." || s.Messages[1].Hydra != "it goes with files" || s.Messages[1].Note != "" {
		t.Fatalf("asked %d times: %+v", len(first), s.Messages[1])
	}
	sent := lastOf(first[0])
	if want := "The text files' words:\n\n`story.md`:\n~~~markdown\n" + strings.TrimSpace(story) + "\n~~~"; !strings.HasPrefix(sent, "What is it about?\n\nAttached file (") || !strings.Contains(sent, want) ||
		!strings.Contains(sent, s.Messages[0].FilesNote) || s.Messages[0].FilesNote == "" {
		t.Fatalf("it was asked\n%s\n\nkept is\n%s", sent, s.Messages[0].FilesNote)
	}

	o.next(toolsSay("In the shelf."))
	if _, err := a.gens.Start(chatReq{SessionID: s.ID, Message: "Where was the lamp?", Model: "plain:30b", Here: true}); err != nil {
		t.Fatal(err)
	}
	hereUntil(t, "the second reply is written", func() bool { s, _ = a.sessions.Get(s.ID); return len(s.Messages) == 4 && s.Messages[3].Status == "" })
	second, _, _ := o.got()
	if said := saidWith(second[len(second)-1]); len(said) != 3 || said[0] != sent {
		t.Errorf("the next turn sends other words for the first message:\n%q", said)
	}

	o.next(toolsSay("On the shelf."))
	if _, err := a.gens.Start(chatReq{SessionID: s.ID, Regenerate: true, Model: "plain:30b", Here: true}); err != nil {
		t.Fatal(err)
	}
	hereUntil(t, "it's written again", func() bool { s, _ = a.sessions.Get(s.ID); return s.Messages[3].Content == "On the shelf." })
	third, _, _ := o.got()
	if said := saidWith(third[len(third)-1]); len(said) != 3 || said[0] != sent {
		t.Errorf("written again it sends other words:\n%q", said)
	}
}

// When Chimera picks who answers, a Head may be the one that draws a picture, but not with a file: it would get your words
// without the file's.
func TestATextFileWithBestAvailable(t *testing.T) {
	a, o := switchApp(t)
	a.tools.mu.Lock()
	a.tools.plugins["pic"] = &installedPlugin{Manifest: PluginManifest{ID: "pic", Name: "Pictures", Summary: "A picture from words.", TaskKinds: []string{"image-generation"},
		Accepts: []string{"image/png"}, OptionalInput: true, Produces: []string{"image/png"}}, Probe: pluginProbe{Have: true}}
	a.tools.mu.Unlock()
	for _, with := range []bool{true, false} {
		o.next(toolsSay("It's a lamp."), toolsSay("It's a lamp."))
		req := chatReq{Message: "Draw a picture of it.", Hydra: true, NoWeb: true}
		if with {
			req.Attachments = []chatAttachment{aFile(t, a, "story.txt", "A lamp on a shelf.")}
		}
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		hereUntil(t, "the reply is written", func() bool { return !a.gens.writes(gen) })
		asked, _, _ := o.got()
		if n := map[bool]int{true: 1, false: 2}[with]; len(asked) != n {
			t.Errorf("with a file: %v, asked %d times", with, len(asked))
		}
		if with && !strings.Contains(lastOf(asked[0]), "~~~text\nA lamp on a shelf.\n~~~") {
			t.Errorf("it was asked\n%s", lastOf(asked[0]))
		}
	}
}

// What doesn't fit into the model's window beside the chat stays out: the model is told how much, and so is the person, and
// there's room left for the answer.
func TestATextFileThatsTooLong(t *testing.T) {
	a, o := switchApp(t)
	long := lots(1, 900, "Line @ has a few words about the lamp.\n")
	noPile := toolsSay(`{"why": "one text", "pile": false}`) // its lines are a list, so that's asked first
	o.next(noPile, toolsSay("A lamp."))
	gen := hydraSends(t, a, chatReq{Message: "Sum it up.", Model: "small:8k", NoWeb: true, Attachments: []chatAttachment{aFile(t, a, "long.txt", long)}})
	s, _ := a.sessions.Get(gen.sessionID)
	asked, _, _ := o.got()
	asked = asked[len(asked)-1:]
	sent, m := lastOf(asked[0]), s.Messages[1]
	n := strings.Count(sent, " has a few words about the lamp.")
	if n < 150 || n > 400 || !strings.Contains(sent, "`long.txt` (its first "+fmtNum(n)+" of 900 lines; ") || !strings.Contains(sent, "Line "+itoaSmall(n)+" has") {
		t.Errorf("%d lines went with it, and it says %q", n, sent[:min(len(sent), 900)])
	}
	if want := "long.txt is longer than there's room for, so only its first " + fmtNum(n) + " of 900 lines went with your message."; m.Note != want {
		t.Errorf("the person is told %q", m.Note)
	}
	tokens := 2048 + docsBudget(8192)/3 // for the answer, and for what's found on the web for a message that needs that
	for _, x := range asked[0]["messages"].([]any) {
		tokens += estimateTokens(x.(map[string]any)["content"].(string))
	}
	if w := int(numCtx(asked[0])); w != 8192 || tokens > w || tokens < w*9/10 {
		t.Errorf("%d tokens in a window of %d", tokens, w)
	}

	// In a chat that's nearly full there's none for it.
	full := a.sessions.New()
	full.Messages = []SessionMessage{{Role: "user", Content: strings.Repeat("word ", 3600)}, {Role: "assistant", Content: "Yes."}}
	if err := a.sessions.Save(full); err != nil {
		t.Fatal(err)
	}
	o.next(noPile, toolsSay("I can't see it."))
	gen = hydraSends(t, a, chatReq{SessionID: full.ID, Message: "Sum it up.", Model: "small:8k", Attachments: []chatAttachment{aFile(t, a, "long.txt", long)}})
	s, _ = a.sessions.Get(gen.sessionID)
	asked, _, _ = o.got()
	if sent := lastOf(asked[len(asked)-1]); !strings.Contains(sent, "`long.txt`: not included, since") || strings.Contains(sent, "Line 1 has") {
		t.Errorf("it was asked\n%s", sent)
	}
	if note := s.Messages[3].Note; !strings.HasPrefix(note, "long.txt didn't go with your message: ") {
		t.Errorf("the person is told %q", note)
	}
}

// Whatever its letters are written in, its words arrive: older Windows programs save in their own way, some as UTF-16.
func TestATextFileInOldLetters(t *testing.T) {
	wide := []byte{0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune("Name,Größe\r\nKrug,groß\r\n")) {
		wide = append(wide, byte(u), byte(u>>8))
	}
	for name, words := range map[string]string{"old.csv": "Name,Gr\xf6\xdfe\r\nKrug,gro\xdf\r\n", "wide.csv": string(wide), "new.csv": "\xef\xbb\xbfName,Größe\r\nKrug,groß\r\n"} {
		a, o := switchApp(t)
		o.next(toolsSay("A jug."))
		hydraSends(t, a, chatReq{Message: "What's in it?", Model: "plain:30b", NoWeb: true, Attachments: []chatAttachment{aFile(t, a, name, words)}})
		asked, _, _ := o.got()
		if sent := lastOf(asked[0]); !strings.Contains(sent, "\n~~~csv\nName,Größe\nKrug,groß\n~~~") || !strings.Contains(sent, "- `"+name+"`: text") {
			t.Errorf("%s: it was asked\n%s", name, sent)
		}
	}
}

// Only that, and only with Hydra on: for anything else it says what goes, and nothing is sent. Without Hydra the answer is the
// one it always was.
func TestWhichFilesGoToAnyModel(t *testing.T) {
	a, o := switchApp(t)
	const (
		always = "pictures go with a message to any model; other files go to a model on this computer that can read them: pick one in Model"
		with   = "pictures go with a message to any model, and with Hydra on so does one text file (txt, md, csv, tsv or json, up to 300 KB); other files go to a model on this computer that can read them: pick one in Model"
	)
	md := func() chatAttachment { return aFile(t, a, "a.md", "Hello.") }
	inFolder := md()
	inFolder.Path = "notes/a.md"
	for name, c := range map[string]struct {
		req  chatReq
		want string
	}{
		"without Hydra":    {chatReq{Attachments: []chatAttachment{md()}}, always},
		"offline":          {chatReq{Hydra: true, Offline: true, Attachments: []chatAttachment{md()}}, always},
		"two of them":      {chatReq{Hydra: true, Attachments: []chatAttachment{md(), aFile(t, a, "b.md", "Hi.")}}, with},
		"a PDF":            {chatReq{Hydra: true, Attachments: []chatAttachment{aFile(t, a, "a.pdf", "%PDF-1.7")}}, with},
		"a program":        {chatReq{Hydra: true, Attachments: []chatAttachment{aFile(t, a, "a.py", "print(1)")}}, with},
		"out of a folder":  {chatReq{Hydra: true, Attachments: []chatAttachment{inFolder}}, with},
		"over 300 KB":      {chatReq{Hydra: true, Attachments: []chatAttachment{aFile(t, a, "a.txt", strings.Repeat("x", alikeFile+1))}}, with},
		"and not 300 KB":   {chatReq{Hydra: true, Attachments: []chatAttachment{aFile(t, a, "a.txt", strings.Repeat("x\n", alikeFile/2))}}, ""},
		"with its letters": {chatReq{Hydra: true, Attachments: []chatAttachment{aFile(t, a, "A.JSON", `{"a": 1}`)}}, ""},
	} {
		c.req.Message, c.req.Model, c.req.Here, c.req.NoWeb = "What's in it?", "plain:30b", true, true
		if c.want == "" {
			o.next(toolsSay("Not much."))
		}
		gen, err := a.gens.Start(c.req)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case c.want == "":
			hereUntil(t, "the reply is written", func() bool { return !a.gens.writes(gen) })
		case err == nil || err.Error() != c.want:
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := len(a.sessions.ListAll()); n != 2 {
		t.Errorf("%d chats, of the two that were sent", n)
	}
}

// A list in it is done as a pile whichever model is picked, also one that couldn't open a file.
func TestAPileInAFileForAnyModel(t *testing.T) {
	_, a, by := pileNet(t, "Studio", "Laptop")
	t.Setenv("HOME", t.TempDir())
	goal := pileMails(24)
	cut := strings.Index(goal, "# The rules")
	gen := alikeSends(t, a, chatReq{Message: strings.TrimSpace(goal[:cut]), Model: "mid:14b", Attachments: []chatAttachment{aFile(t, a, "mails.md", goal[cut:])}})
	s, r := hydraDone(t, a, gen.sessionID)
	if r == nil || r.State != "done" || !slices.Equal(theMails(t, s.Messages[1].Content), upTo(24)) || s.Messages[0].FilesNote == "" {
		t.Fatalf("%+v, %+v", r, s.Messages[1])
	}
	for name, o := range by {
		if len(o.was("part")) == 0 {
			t.Errorf("%s had none", name)
		}
	}
}

// The page takes the same, and says it in the same words (testdata/web_hydra_file_test.js, web/hydra.js, web/app.js).
func TestThePageTakesATextFile(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	kinds := strings.Join(slices.Sorted(maps.Keys(alikeFiles)), ",")
	if out, err := exec.Command(node, "testdata/web_hydra_file_test.js", kinds, fmt.Sprint(alikeFile), hydraFileIs).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
