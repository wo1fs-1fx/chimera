package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// What a plan is, what a drawing's boxes say about its order, and how a change is told
// (testdata/web_plans_test.js: web/plan-read.js, which the chat's page and the board share).
func TestAPlansChangesAreToldInWords(t *testing.T) { pageAgrees(t, "web_plans_test.js", nil) }

// The board is one page on an origin of its own, with everything in it.
func TestThePlanBoardIsOnePageOfItsOwn(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	mac := newPhoneClient(t, srv.URL, "Mac")
	code, page, h := mac.do("GET", "/plan-board", "", false)
	csp := h.Get("Content-Security-Policy")
	if code != 200 || !strings.HasPrefix(csp, "sandbox allow-scripts;") || strings.Contains(csp, "allow-same-origin") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("the board: %d, %q", code, csp)
	}
	for _, mark := range []string{"/*excalidraw.css*/", "/*excalidraw.js*/", "/*plan-read.js*/", "/*board.js*/"} {
		if !strings.Contains(string(planBoardHTML), mark) {
			t.Errorf("board.html has no place for %s", mark)
		}
		if strings.Contains(page, mark) {
			t.Errorf("%s was left empty in the page", mark)
		}
	}
	// A script that held its own closing tag would end there, and the rest of it would stand on the page as words.
	open, shut := len(regexp.MustCompile(`(?i)<script[\s>]`).FindAllString(page, -1)), len(regexp.MustCompile(`(?i)</script[\s>]`).FindAllString(page, -1))
	if want := strings.Count(string(planBoardHTML), "</script>"); shut != want || open < want {
		t.Errorf("the page has %d openings and %d ends of a script, want %d", open, shut, want)
	}
	tags := page
	for _, in := range []string{"script", "style"} {
		tags = regexp.MustCompile(`(?is)(<`+in+`[^>]*>).*?</`+in+`>`).ReplaceAllString(tags, "$1")
	}
	if m := regexp.MustCompile(`(?i)<(?:[a-z]+[^>]+src|link)[^>]*>`).FindString(tags); m != "" || len(tags) > 20000 {
		t.Errorf("the page loads something: %s", m)
	}
	again, _ := http.NewRequest("GET", srv.URL+"/plan-board", nil)
	again.Header.Set("If-None-Match", h.Get("ETag"))
	if res, err := http.DefaultClient.Do(again); err != nil || res.StatusCode != http.StatusNotModified {
		t.Errorf("the same board asked for again: %v %v", res, err)
	}
	if code, words, _ := mac.do("GET", "/plan-board/licences", "", false); code != 200 || !strings.Contains(words, "@excalidraw/excalidraw") || !strings.Contains(words, "MIT") {
		t.Errorf("whose work is in it: %d, %d letters", code, len(words))
	}
}

func TestAPlansDrawingStaysWithItsReply(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	mac := newPhoneClient(t, srv.URL, "Mac")
	s := a.sessions.New()
	s.Title, s.Messages = "A plan", []SessionMessage{{Role: "user", Content: "Plan a game."}, {Role: "assistant", Content: "1. **Rules**\n2. **Level**\n3. **Test**"},
		{Role: "user", Content: "And now?"}, {Role: "assistant", Status: "pending"}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	was, _ := a.sessions.Get(s.ID)
	at := "/api/sessions/" + s.ID + "/messages/"
	const drawing = `{"of":"1a2b","elements":[{"id":"a","type":"rectangle","x":1.5}]}`
	if code, body, _ := mac.do("PUT", at+"1/drawing", drawing, false); code != 200 {
		t.Fatalf("a drawing: %d %s", code, body)
	}
	got, _ := a.sessions.Get(s.ID)
	var kept bytes.Buffer // a chat's file is indented
	if d := got.Messages[1].Drawing; d == nil || d.Of != "1a2b" || json.Compact(&kept, d.Elements) != nil || kept.String() != `[{"id":"a","type":"rectangle","x":1.5}]` {
		t.Errorf("kept as %+v", d)
	}
	if !got.Updated.Equal(was.Updated) {
		t.Error("a drawing moved the chat up the list")
	}
	if _, body, _ := mac.do("GET", "/api/sessions/"+s.ID, "", false); !strings.Contains(body, `"drawing":{"of":"1a2b"`) {
		t.Errorf("the page doesn't get it back: %.300s", body)
	}
	// The model gets the plan's words, and a message with what was changed; never the drawing.
	for _, m := range chatHistory(got.Messages) {
		if strings.Contains(m.Content, "rectangle") {
			t.Errorf("the drawing went to the model: %s", m.Content)
		}
	}
	// Asked for the chat, Chimera has seen that nobody is writing its last reply any more: here somebody is.
	_, _ = a.sessions.Edit(s.ID, func(s *Session) { s.Messages[3].Status = "pending" })
	for _, c := range []struct {
		what, path, body string
		want             int
	}{
		{"on what the person wrote", at + "0/drawing", drawing, 409},
		{"on a reply that's still being written", at + "3/drawing", drawing, 409},
		{"past the last message", at + "9/drawing", drawing, 409},
		{"on no message", at + "x/drawing", drawing, 404},
		{"in no chat", "/api/sessions/nosuchchat00/messages/1/drawing", drawing, 404},
		{"that's no list", at + "1/drawing", `{"of":"1a2b","elements":{"a":1}}`, 400},
		{"of too long a name", at + "1/drawing", `{"of":"` + strings.Repeat("a", 65) + `","elements":[]}`, 400},
		{"that's too big", at + "1/drawing", `{"of":"1","elements":["` + strings.Repeat("a", planDrawingMax) + `"]}`, 400},
	} {
		if code, body, _ := mac.do("PUT", c.path, c.body, false); code != c.want {
			t.Errorf("a drawing %s: %d %s, want %d", c.what, code, body, c.want)
		}
	}
	if code, _, _ := mac.do("PUT", at+"1/drawing", drawing, true); code != 403 {
		t.Errorf("without Chimera's own header: %d", code)
	}
	if got, _ := a.sessions.Get(s.ID); got.Messages[1].Drawing == nil || got.Messages[1].Drawing.Of != "1a2b" {
		t.Error("a refused drawing took the place of the kept one")
	}
	if code, body, _ := mac.do("PUT", at+"1/drawing", `{"of":"","elements":null}`, false); code != 200 {
		t.Fatalf("starting over: %d %s", code, body)
	}
	if got, _ := a.sessions.Get(s.ID); got.Messages[1].Drawing != nil {
		t.Error("starting over kept the drawing")
	}
}

// Plans are changed, and diagrams drawn, on a phone too.
func TestAPhoneMayDraw(t *testing.T) {
	for _, r := range []*http.Request{httptest.NewRequest("GET", "/plan-board", nil), httptest.NewRequest("GET", "/plan-board/licences", nil),
		httptest.NewRequest("PUT", "/api/sessions/abc/messages/1/drawing", nil), httptest.NewRequest("POST", "/api/diagram", nil)} {
		if why := phoneRefused(r); why != "" {
			t.Errorf("%s %s from a phone: %s", r.Method, r.URL.Path, why)
		}
	}
}

// The styles of the board and of diagrams reach nothing else on the page: each of their rules names something of their own.
// The board's top was called plan-head, as a long task's title is, and moved the words beside that by three pixels.
func TestTheBoardsAndTheDiagramsStylesStayTheirOwn(t *testing.T) {
	names := regexp.MustCompile(`\.([a-zA-Z][\w-]*)`)
	others := map[string]bool{}
	files, _ := filepath.Glob("web/*")
	for _, f := range files {
		b, _ := os.ReadFile(f)
		switch base := filepath.Base(f); {
		case strings.HasPrefix(base, "plan") || strings.HasPrefix(base, "diagrams."):
		case strings.HasSuffix(base, ".css"):
			for _, m := range names.FindAllStringSubmatch(string(b), -1) {
				others[m[1]] = true
			}
		case strings.HasSuffix(base, ".js") || strings.HasSuffix(base, ".html"):
			for _, m := range regexp.MustCompile(`class="([^"]*)"`).FindAllStringSubmatch(string(b), -1) {
				for _, c := range strings.Fields(m[1]) {
					others[c] = true
				}
			}
		}
	}
	if !others["plan-title"] || !others["dialog"] {
		t.Fatal("the page's own names weren't found")
	}
	for _, f := range []string{"web/plans.css", "web/diagrams.css"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		rules, n := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(string(b), ""), 0
		for _, m := range regexp.MustCompile(`([^{}]+)\{`).FindAllStringSubmatch(rules, -1) {
			if strings.HasPrefix(strings.TrimSpace(m[1]), "@") {
				continue
			}
			for _, one := range strings.Split(m[1], ",") {
				n++
				own := func(c []string) bool { return !others[c[1]] }
				if !slices.ContainsFunc(names.FindAllStringSubmatch(one, -1), own) && !strings.Contains(one, `[data-lang="d2"]`) {
					t.Errorf("%s: %q reaches into another part of the page", f, strings.TrimSpace(one))
				}
			}
		}
		if n < 5 {
			t.Errorf("%s: only %d rules were read", f, n)
		}
	}
}
