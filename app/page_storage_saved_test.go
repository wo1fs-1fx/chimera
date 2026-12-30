package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// Chimera's to-do list, board, flashcards and adventure say whether what's put in lasts. In a chat's page it doesn't, though
// saving works there (page_storage.go): they promise it only where a browser keeps it.
func TestASkillsPageSaysWhenNothingLasts(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	p := openPage(t, srv.URL)
	for _, c := range []struct{ skill, do, look, lasts, not string }{
		{"list-app", `app.add("Call Alex")`, "#saved", "Saved on this device", "Not saved: "},
		{"kanban-board", `board.addCard(board.state().cols[0].id, { title: "Call Alex" })`, "#saved", "Saved on this device", "Not saved: "},
		{"flashcards", `(cards.flipped || document.querySelector("#show").click(), cards.grade(true))`, "#stats", "saved in this browser", "this page can't save, so it lasts this visit"},
		{"text-adventure", `adv.save()`, "#note", "Saved.", "Saved for this visit"},
	} {
		html, err := os.ReadFile("skills/" + c.skill + "/templates/" + c.skill + ".html")
		if err != nil {
			t.Fatal(err)
		}
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(html)
		}))
		t.Cleanup(site.Close)
		for _, x := range [][3]string{{"a chat's page", srv.URL + "/preview/" + a.previews.add(string(html), "") + "/", c.not}, {"a page with an address of its own", site.URL + "/", c.lasts}} {
			p.call("Page.navigate", map[string]any{"url": x[1]})
			p.untilTrue(`location.href === `+jsArg(x[1])+` && document.readyState === "complete"`, "open: "+c.skill)
			if got := p.eval(`(` + c.do + `, document.querySelector("` + c.look + `").textContent)`); !strings.Contains(got, x[2]) {
				t.Errorf("%s, %s, once something is put in: %q, want %q", c.skill, x[0], got, x[2])
			}
		}
	}
}
