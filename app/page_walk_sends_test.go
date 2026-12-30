package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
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
	w := walkedSite(t, map[string]string{"index.html": walkTestPage("Contact", form("contact", "https://forms.example.com/f/abc")+form("local", lamp.URL+"/take")+
		`<p id="lamp"></p><button onclick="fetch('`+lamp.URL+`/off')">Lamp off</button><script>fetch("`+lamp.URL+`/state").then((r) => { document.getElementById("lamp").textContent = "The lamp is " + (r.ok ? "there." : "away."); });</script>`)})
	mu.Lock()
	defer mu.Unlock()
	if len(came) == 0 || slices.ContainsFunc(came, func(s string) bool { return s != "GET /state" }) { // what it shows as it opens it gets, each time
		t.Errorf("the lamp got %q", came)
	}
	said := mustJSON(w)
	if !strings.Contains(said, `"forms":2`) || strings.Contains(said, "Failed to fetch") || strings.Contains(said, "can't be reached") || strings.Contains(said, "it failed") || strings.Contains(said, "contact is") {
		t.Errorf("the walk: %s", said)
	}
}

// Its thanks break: that's the page's own doing, though nobody got the form, and it's said. It was passed over for an hour on Dec 30
// 2026, as what breaks where the page got no answer is.
func TestAFormThatBreaksOnceItsSent(t *testing.T) {
	w := walkedSite(t, map[string]string{"index.html": walkTestPage("Contact", `<form id="ask"><label>Name <input name="who" required></label><button>Send</button><p role="status"></p></form>
<script>document.getElementById("ask").onsubmit = async (e) => { e.preventDefault(); await fetch("https://forms.example.com/f/abc", { method: "POST", body: new FormData(e.target) }); document.getElementById("thanks").hidden = false; };</script>`)})
	if said := mustJSON(w); !strings.Contains(said, "sending the form") || !strings.Contains(said, "breaks") {
		t.Errorf("the walk: %s", said)
	}
}
