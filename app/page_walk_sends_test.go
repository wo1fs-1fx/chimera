package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// check_site fills in a site's forms and sends them, with a made-up name in them. What a script of the page sends then goes to
// nobody: the page hears that it was taken, so that its thanks can be looked at, and a lamp at home hears nothing. A contact form
// on a site for a customer would have had Alex in it at each check.
func TestTheWalkSendsNoFormToAnybody(t *testing.T) {
	var mu sync.Mutex
	var came []string
	lamp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		mu.Lock()
		came = append(came, q.Method+" "+q.URL.Path)
		mu.Unlock()
		w.Header().Set("Access-Control-Allow-Origin", "*")
	}))
	defer lamp.Close()
	form := func(id, to string) string {
		return `<form id="` + id + `"><label>Name <input name="who" required></label><button>Send ` + id + `</button><p role="status"></p></form>
<script>document.getElementById("` + id + `").onsubmit = async (e) => { e.preventDefault(); const p = e.target.querySelector("p"); try { const r = await fetch("` + to + `", { method: "POST", body: new FormData(e.target) }); p.textContent = r.ok && (await r.json()).ok ? "Thank you, we got it." : "Error: it failed."; window.said = p.textContent; document.title = "` + id + ` " + p.textContent; } catch (x) { p.textContent = "Error: we can't be reached."; window.said = p.textContent; } };</script>`
	}
	w := walkedSite(t, map[string]string{"index.html": walkTestPage("Contact", form("contact", "https://forms.example.com/f/abc")+`<button onclick="fetch('`+lamp.URL+`/off')">Lamp off</button>`)})
	mu.Lock()
	defer mu.Unlock()
	if len(came) > 0 {
		t.Errorf("the lamp got %q", came)
	}
	said := mustJSON(w)
	if !strings.Contains(said, `"forms":1`) || strings.Contains(said, "can't be reached") || strings.Contains(said, "it failed") || strings.Contains(said, "contact is") {
		t.Errorf("the walk: %s", said)
	}
}
