package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A page that loads itself again once, or shows an intro once, goes by what it kept the load before. In the chat and in a
// window of its own it finds that, and comes to its end.
func TestAPageLoadsItselfAgainOnlyOnce(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	const newer = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Weather</title></head><body><h1>Weather</h1><p id="out">Loading</p>
<script>
try {
  if (localStorage.getItem("version") !== "1.2") { localStorage.clear(); localStorage.setItem("version", "1.2"); location.reload(); }
} catch (e) { /* no storage here: go on without it */ }
document.getElementById("out").textContent = "Sunny";
parent.postMessage({ say: "the weather" }, "*");
</script></body></html>`
	a, _, sess, folder := chatServer(t)
	for name, text := range map[string]string{
		"index.html": `<!doctype html><html lang="en"><head><title>Bakery</title><script>try { if (!sessionStorage.getItem("seen")) location.replace("intro.html"); } catch (e) {}</script></head><body><h1>Open 7 to 5</h1><script>parent.postMessage({ say: "the site" }, "*");</script></body></html>`,
		"intro.html": `<!doctype html><html lang="en"><head><title>Bakery</title></head><body><h1>Fresh every morning</h1><script>parent.postMessage({ say: "the intro" }, "*"); setTimeout(() => { try { sessionStorage.setItem("seen", "1"); } catch (e) {} location.replace("index.html"); }, 300);</script></body></html>`,
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.sessions.Edit(sess.ID, func(s *Session) {
		s.Folder = folder
		s.Messages = []SessionMessage{{Role: "user", Content: "the weather"}, {Role: "assistant", Content: "Here it is.\n\n```html\n" + newer + "\n```"},
			{Role: "user", Content: "a site"}, {Role: "assistant", Content: "It's there.", Rounds: []ToolRound{{Calls: []ToolCall{{Name: "write_file", File: "index.html", Sum: "x", Result: "Saved."}}}}}}
	}); err != nil {
		t.Fatal(err)
	}
	var loads atomic.Int32
	routes := a.routes()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/preview/") {
			loads.Add(1)
		}
		routes.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	p := openPage(t, srv.URL)
	p.eval(`document.querySelector("#setup").hidden = true; window.told = []; addEventListener("message", (e) => { if (e.data && e.data.say) told.push(e.data.say); }); 1`)
	p.press(`.modes [data-view="chat"]`)
	p.eval(`openSession("` + sess.ID + `").then(() => { for (const b of document.querySelectorAll('#messages [data-code-act="preview"]')) if (!b.closest(".previewing")) b.click(); return 1; })`)
	p.untilTrue(`told.includes("the weather")`, "showing the weather")
	p.eval(`document.querySelector("#messages .pagefile").scrollIntoView(); 1`)
	p.untilTrue(`told.filter((x) => x !== "the weather").length > 1`, "past the intro")
	time.Sleep(1500 * time.Millisecond)
	if got := p.eval(`[told.filter((x) => x === "the weather").length < 3, told.filter((x) => x !== "the weather").join(" > ")].join()`); got != "true,the intro > the site" {
		t.Errorf("in the chat: %s: %s", got, p.eval(`told.slice(0, 12).join(" > ")`))
	}
	links := strings.Fields(p.eval(`[...document.querySelectorAll("#messages .preview-bar a.btn")].map((a) => a.href).join(" ")`))
	for i, shows := range []string{"Sunny", "Open 7 to 5"} {
		loads.Store(0)
		p.call("Page.navigate", map[string]any{"url": links[i]})
		time.Sleep(2500 * time.Millisecond)
		n, now := loads.Load(), "" // a page that's on its way elsewhere gives no answer
		for end := time.Now().Add(5 * time.Second); !strings.Contains(now, shows) && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if res, err := p.cc.call(p.ctx, "Runtime.evaluate", map[string]any{"expression": `document.body.innerText`}); err == nil {
				now = string(res)
			}
		}
		if n > 4 || !strings.Contains(now, shows) {
			t.Errorf("in a window of its own: %d loads in two seconds and a half, and it shows %s, want %q", n, now, shows)
		}
	}
	if got, _, _ := toolCall(t, &toolSet{app: a, folder: folder, set: toolSetVersion}, "check_page", `{"path":"index.html"}`); !strings.Contains(got, "Open 7 to 5") {
		t.Errorf("check_page never comes to the site: %.300s", got)
	}

	// Safari and Chimera's window on a Mac empty a window's name at each load, and what was kept with it: there it ends all the same.
	own, gets := srv.URL+"/preview/"+a.previews.add(newer, "")+"/", ""
	for range 9 {
		req, _ := http.NewRequest("GET", own, nil)
		req.Header.Set("Sec-Fetch-Dest", "document")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		gets += strconv.Itoa(strings.Count(string(b), pageStorageJS))
	}
	if gets != "111111100" {
		t.Errorf("opened nine times in a row, it gets somewhere to keep things: %s", gets)
	}
}
