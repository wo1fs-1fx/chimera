package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A tool took a message that a model should have done ("Have a model do it" under its reply): the message goes once more, to a
// model and past every tool. What the tool made stays in the chat, and no model hears of it: a chat with a tool's reply in it
// tells its model that it can't make such things itself, and it would have said so of the very thing it's asked for.
func TestAModelDoesWhatAToolTook(t *testing.T) {
	o := newPicOllama(t)
	a, _ := pictureApp(t, o.srv.URL)
	gateMeshes(a, 2)
	o.gate = func(string) (bool, bool) { return true, true }
	at := time.Now().Add(-time.Hour)
	ask := "make a 3d mesh of a treasure chest"
	chat := &Session{ID: randomID(6), Title: "A chest", Created: at, Start: &ChatStart{Version: noteVersion, At: at, ToolsSince: at}, Messages: []SessionMessage{
		{Role: "user", Content: ask, At: at},
		{Role: "assistant", Content: "Mesh A made one file.", Plugin: "a-mesh", Model: "Mesh A", Device: "Gaming laptop", At: at, Files: []SessionFile{{ID: "f1", Name: "chest.glb", MIME: "model/gltf-binary"}}}}}
	if err := a.sessions.Save(chat); err != nil {
		t.Fatal(err)
	}
	send := func(req chatReq) (*Session, string) {
		t.Helper()
		req.SessionID = chat.ID
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, err := a.sessions.Get(chat.ID)
		if err != nil {
			t.Fatal(err)
		}
		last, _, _ := o.last()
		return s, fmt.Sprint(last["messages"])
	}
	heard := func(what, sent string, times int) {
		t.Helper()
		if n := strings.Count(sent, ask); n != times {
			t.Errorf("%s: the message was sent %d times: %s", what, n, sent)
		}
		if strings.Contains(sent, chatHeadsNote) || strings.Contains(sent, "Mesh A") || strings.Contains(sent, "[Chimera: this message went to") {
			t.Errorf("%s: the model hears of the tool: %s", what, sent)
		}
	}

	k := 0
	s, sent := send(chatReq{ByModel: &k})
	heard("the first time", sent, 1)
	if len(s.Messages) != 4 || s.Messages[1].Plugin != "a-mesh" || len(s.Messages[1].Files) != 1 || !s.Messages[2].Again || s.Messages[2].Content != ask || s.Messages[3].Plugin != "" || s.Messages[3].Content != "ok" {
		t.Fatalf("the chat is %+v", s.Messages)
	}
	if len(o.askedAbout()) != 0 {
		t.Errorf("a tool was asked about: %v", o.askedAbout())
	}
	if s.Title != "A chest" {
		t.Errorf("the chat is called %q now", s.Title)
	}
	// Written again it's a model's again, and what's said after it goes as in any chat.
	s, sent = send(chatReq{Regenerate: true})
	heard("written again", sent, 1)
	if len(s.Messages) != 4 || !s.Messages[2].Again || s.Messages[3].Plugin != "" || len(o.askedAbout()) != 0 {
		t.Fatalf("written again: %+v, and tools asked about: %v", s.Messages, o.askedAbout())
	}
	s, sent = send(chatReq{Message: "thank you"})
	heard("the next message", sent, 1)
	if len(s.Messages) != 6 || s.Messages[4].Again {
		t.Fatalf("the next message: %+v", s.Messages)
	}
	// Only the last message, and only one that a tool answered.
	for _, k := range []int{-1, 0, 2, 4, 9} {
		if _, err := a.gens.Start(chatReq{SessionID: chat.ID, ByModel: &k}); err == nil {
			t.Errorf("message %d was sent again", k)
		}
	}
	if _, err := a.gens.Start(chatReq{ByModel: &k}); err == nil {
		t.Error("a message of no chat was sent again")
	}
}

// One that came with a picture takes it along, to a model that sees.
func TestAModelGetsThePictureAToolTook(t *testing.T) {
	o := newPicOllama(t)
	a, _ := pictureApp(t, o.srv.URL)
	gateMeshes(a, 1)
	o.gate = func(string) (bool, bool) { return true, true }
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "chair.png"), circlePNG(t, 320, 208), 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour)
	chat := &Session{ID: randomID(6), Title: "A chair", Created: at, Folder: folder, Start: &ChatStart{Version: noteVersion, At: at, ToolsSince: at}, Messages: []SessionMessage{
		{Role: "user", Content: "make a 3d mesh of this chair", At: at, Attached: []AttachedFile{{Path: "chair.png", Kind: "picture"}}, AttachedIn: folder, FilesNote: "[Attached: chair.png]"},
		{Role: "assistant", Content: "Mesh A made one file.", Plugin: "a-mesh", Model: "Mesh A", At: at}}}
	if err := a.sessions.Save(chat); err != nil {
		t.Fatal(err)
	}
	k := 0
	gen, err := a.gens.Start(chatReq{SessionID: chat.ID, ByModel: &k})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	last, chats, _ := o.last()
	_, images := sentImages(t, last)
	if chats != 1 || last["model"] != "qwen3.8:27b" || len(images[len(images)-1]) != 1 {
		t.Errorf("%d chats, the last with %v and %v pictures", chats, last["model"], images)
	}
	if s, _ := a.sessions.Get(chat.ID); len(s.Messages) != 4 || len(s.Messages[2].Attached) != 1 || s.Messages[3].Plugin != "" {
		t.Errorf("the chat is %+v", s.Messages)
	}
	if len(o.askedAbout()) != 0 {
		t.Errorf("a tool was asked about: %v", o.askedAbout())
	}
}

// Who made a tool's reply, and the button under it, on the page.
func TestThePageSaysThatAToolMadeIt(t *testing.T) { pageAgrees(t, "web_tool_made_test.js", nil) }
