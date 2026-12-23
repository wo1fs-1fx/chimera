package main

import (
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
