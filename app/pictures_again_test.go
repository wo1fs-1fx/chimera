package main

import (
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A picture sent with a message in a chat whose page was changed by edits ("put this logo at the top"): the model gets the
// page as it stands now with it, as with any message there. Without it no message held the page at all, while an older
// copy's place said it was in the newest one, so the model had to make a page up.
func TestAPictureGoesWithThePageAsItStandsNow(t *testing.T) {
	o := newPicOllama(t)
	a, up := pictureApp(t, o.srv.URL)
	page := func(title string) string {
		return "Here it is.\n\n```html\n<!doctype html>\n<html><body>\n" + title + "\n<p>Green tea.</p>\n</body></html>\n```\n"
	}
	at := time.Now().Add(-time.Hour)
	sess := a.sessions.New()
	sess.Messages = []SessionMessage{
		{Role: "user", Content: "make a page about tea", At: at},
		{Role: "assistant", Content: page("<h1>Tea</h1>"), Model: "qwen3.8:27b", At: at},
		{Role: "user", Content: "make the title bigger", EditLine: pageEditAsk, At: at},
		{Role: "assistant", Content: page(`<h1 class="big">Tea</h1>`), Edits: "The title is bigger.\n\n<<<<<<< FIND\n<h1>Tea</h1>\n=======\n<h1 class=\"big\">Tea</h1>\n>>>>>>> END", Model: "qwen3.8:27b", At: at},
	}
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what string
		pics []chatAttachment
	}{{"a message", nil}, {"one with a picture", []chatAttachment{up("logo.png", circlePNG(t, 320, 200))}}} {
		gen, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "put a line about oolong at the top", Model: "qwen3.8:27b", Here: true, Attachments: c.pics})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		req, _, _ := o.last()
		contents, images := sentImages(t, req)
		n := len(contents) - 1
		if got := contents[n]; !strings.HasPrefix(got, "put a line about oolong") || !strings.Contains(got, pageNowHead) || strings.Count(got, `<h1 class="big">Tea</h1>`) != 1 || !strings.HasSuffix(got, pageTypedAsk) {
			t.Errorf("%s went without the page as it stands now, or without how to answer:\n%s", c.what, got)
		}
		if len(images[n]) != len(c.pics) || (len(c.pics) > 0) != strings.Contains(contents[n], "Picture 1 was shown to qwen3.8:27b with this message") {
			t.Errorf("%s: %d pictures, told:\n%s", c.what, len(images[n]), contents[n])
		}
	}
}

// A message written again, or changed, goes with the pictures that no model was shown, or told of, the first time: a model
// that sees, picked after one that doesn't, sees them, and all else the message went with stays. One they were switched off
// for goes without them again.
func TestPicturesGoWithAMessageWrittenAgain(t *testing.T) {
	o := newPicOllama(t)
	a, up := pictureApp(t, o.srv.URL)
	sid, blind, sees := "", "qwen3:14b", "qwen3.8:27b"
	send := func(req chatReq) (user, reply SessionMessage, sent string, pics int) {
		t.Helper()
		req.SessionID, req.Here = sid, true
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		sid = gen.sessionID
		s, _ := a.sessions.Get(sid)
		body, _, _ := o.last()
		contents, images := sentImages(t, body)
		n := len(contents) - 1
		return s.Messages[0], s.Messages[1], contents[n], len(images[n])
	}
	looks := func() int { _, _, n := o.last(); return n }

	user, reply, sent, pics := send(chatReq{Message: "what are these?", Model: blind,
		Attachments: []chatAttachment{up("a.png", circlePNG(t, 320, 200)), up("b.png", circlePNG(t, 300, 240))}})
	if pics != 0 || strings.Count(sent, "What it shows: ") != 2 || looks() != 2 || !strings.Contains(reply.Note, "The pictures went as words") {
		t.Fatalf("to a model that doesn't see: %d pictures, %d looks, %q\n%s", pics, looks(), reply.Note, sent)
	}
	docs := "[Chimera: passages from the person's own documents.]"
	a.sessions.Edit(sid, func(s *Session) { s.Messages[0].DocsLine = docs })
	if _, reply, again, _ := send(chatReq{Regenerate: true, Model: blind}); again != sent+"\n\n"+docs || looks() != 2 || reply.Note != "" {
		t.Fatalf("written again by it: %d looks, %q, sent\n%s", looks(), reply.Note, again)
	}
	// Its folder away: what was said of them stands, and the reply says why it saw none.
	if err := os.Rename(user.AttachedIn, user.AttachedIn+".away"); err != nil {
		t.Fatal(err)
	}
	if _, reply, again, pics := send(chatReq{Regenerate: true, Model: sees}); again != sent+"\n\n"+docs || pics != 0 || !strings.Contains(reply.Note, "couldn't read them in "+user.AttachedIn) {
		t.Fatalf("written again with its folder away: %d pictures, %q, sent\n%s", pics, reply.Note, again)
	}
	os.Rename(user.AttachedIn+".away", user.AttachedIn)
	user, _, sent, pics = send(chatReq{Regenerate: true, Model: sees})
	if pics != 2 || shownCount(user.Attached) != 2 || !strings.Contains(sent, "Pictures 1 and 2 were shown to qwen3.8:27b") && !strings.Contains(sent, "Pictures 1 to 2 were shown to qwen3.8:27b") || strings.Count(sent, docs) != 1 || !strings.HasPrefix(sent, "what are these?") {
		t.Fatalf("written again by one that sees: %d pictures, %d kept, sent\n%s", pics, shownCount(user.Attached), sent)
	}

	// As a Stop leaves it while its pictures are looked at: only their facts are there.
	stopped := func(off bool) {
		a.sessions.Edit(sid, func(s *Session) {
			m := &s.Messages[0]
			for i := range m.Attached {
				m.Attached[i].Seen, m.Attached[i].Shows = SentPicture{}, ""
			}
			_, m.FilesNote = describeAttachmentsWith(m.AttachedIn, m.Attached, 9000, noteExtras{})
			m.NoPics = off
		})
	}
	stopped(false)
	if _, reply, sent, _ = send(chatReq{Regenerate: true, Model: blind}); strings.Count(sent, "What it shows: ") != 2 || !strings.Contains(reply.Note, "The pictures went as words") {
		t.Fatalf("stopped, then written again: %q\n%s", reply.Note, sent)
	}
	stopped(false)
	zero := 0
	if _, _, sent, pics = send(chatReq{EditAt: &zero, Message: "what are those?", Model: sees}); pics != 2 || !strings.HasPrefix(sent, "what are those?") {
		t.Fatalf("stopped, then changed: %d pictures\n%s", pics, sent)
	}
	stopped(true)
	if user, _, _, pics = send(chatReq{Regenerate: true, Model: sees}); pics != 0 || !user.NoPics {
		t.Fatalf("switched off: %d pictures went", pics)
	}
}

// So does an engine that sees, picked after one that doesn't.
func TestAnEngineThatSeesIsShownAMessagesPicturesWhenItsWrittenAgain(t *testing.T) {
	a, logPath, proj, e, up := seeingApp(t, nil)
	defer func(f func() (int64, bool)) { freeBesideEngineNow = f }(freeBesideEngineNow)
	freeBesideEngineNow = func() (int64, bool) { return 64 << 30, true }
	engine := func(vision string) { // the one engine there is, with eyes or without
		at := filepath.Join(a.dataDir, "engines.json")
		var specs []EngineSpec
		b, _ := os.ReadFile(at)
		json.Unmarshal(b, &specs)
		specs[0].Vision = vision
		b, _ = json.Marshal(specs)
		os.WriteFile(at, b, 0o644)
		touch(t, at)
	}
	for _, off := range []bool{false, true} {
		engine("")
		on := !off
		gen, err := a.gens.Start(chatReq{Message: "what is this?", Model: "engine:fake", Thinking: "off", Describe: &on,
			Attachments: []chatAttachment{up("red.png", pngOf(t, flat(100, 50, color.NRGBA{220, 20, 20, 255})))}})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		if m := s.Messages[0]; shownCount(m.Attached) != 0 || (m.Attached[0].Shows == "") != off || m.NoPics != off {
			t.Fatalf("switched off %v, to an engine that doesn't see: %+v", off, m)
		}
		engine(proj)
		if gen, err = a.gens.Start(chatReq{SessionID: s.ID, Regenerate: true, Model: "engine:fake", Thinking: "off"}); err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ = a.sessions.Get(s.ID)
		msgs := lastRequest(t, logPath)["messages"].([]any)
		b, _ := json.Marshal(msgs[len(msgs)-1])
		if went := strings.Count(string(b), `"image_url":{`); (went == 1) == off || (shownCount(s.Messages[0].Attached) == 1) == off || strings.Contains(string(b), "was shown to Fake Flash") == off {
			t.Fatalf("switched off %v, written again by one that sees: %d pictures went, sent %.900s", off, went, b)
		}
	}
	if asked, _ := e.counts(); asked != 1 {
		t.Fatalf("looked at %d times", asked)
	}
}
