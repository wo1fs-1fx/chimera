package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

// serverAtHome is a program on this computer that a page speaks with, like a model or a house's lamps. It notes what it's asked, and what
// comes through a socket.
func serverAtHome(t *testing.T) (url string, came func() []string) {
	var mu sync.Mutex
	var all []string
	put := func(s string) {
		mu.Lock()
		all = append(all, s)
		mu.Unlock()
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Header.Get("Upgrade") != "" {
			c, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			defer c.Close()
			sum := sha1.Sum([]byte(q.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
			fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(sum[:]))
			for r := bufio.NewReader(c); ; {
				head := make([]byte, 6) // what a browser says is short here, and masked
				if _, err := io.ReadFull(r, head); err != nil {
					return
				}
				body := make([]byte, head[1]&0x7f)
				if _, err := io.ReadFull(r, body); err != nil {
					return
				}
				for i := range body {
					body[i] ^= head[2+i%4]
				}
				if head[0]&0xf == 1 {
					put("socket: " + string(body))
					_, _ = c.Write(append([]byte{0x81, byte(len(body))}, body...)) // and everybody hears it
				}
			}
		}
		put(q.Method + " " + q.URL.Path)
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "*, Authorization")
		w.Header().Set("Content-Type", "application/json")
		if q.Method != "OPTIONS" {
			_, _ = io.WriteString(w, `{"state": "on", "message": {"content": "hello"}, "lamps": ["one", "two"], "results": [{"title": "One"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := slices.Clone(all)
		slices.Sort(out)
		return slices.Compact(out)
	}
}

// A page that speaks with a program at home, as models write it for a house's lamps or a model of one's own. What it asks for as it opens it
// gets. What a press or a form brings goes nowhere, and what breaks for that isn't held against the page, but its own faults are.
func TestAPageWithAServerAtHome(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	const out, draw = `<p id="out">Nothing yet.</p>`, `document.getElementById("chart").textContent = "drawn";`
	show := func(what string) string { return `document.getElementById("out").textContent = ` + what + `;` }
	places := make(chan struct{}, 3)
	for name, c := range map[string]struct {
		body string // HOME stands for the server's address
		came string // what gets there
		said string // in what's wrong with it, "" for nothing about its scripts
	}{
		"a model of one's own is asked": {out + `<button id="b">Ask</button><script>document.getElementById("b").onclick = async () => { const r = await fetch("HOME/api/chat", { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" }); const d = await r.json(); ` + show("d.message.content") + ` };</script>`, "", ""},
		"a list by POST as it opens":    {out + `<script>fetch("HOME/graphql", { method: "POST", body: "{}" }).then((r) => r.json()).then((d) => { ` + show("d.lamps.join()") + ` });</script>`, "", ""},
		"with a key, as it opens and by a press": {out + `<button id="b">Again</button><script>const load = () => fetch("HOME/lamps", { headers: { Authorization: "Bearer abc" } }).then((r) => r.json()).then((d) => { ` + show("d.lamps.join()") + ` }); load(); document.getElementById("b").onclick = load;</script>`,
			"GET /lamps|OPTIONS /lamps", ""},
		"a form that sends JSON": {`<form id="f"><label>Name <input name="who" required></label><button>Send</button><p role="status" id="p"></p></form><script>document.getElementById("f").onsubmit = async (e) => { e.preventDefault(); const p = document.getElementById("p");
try { const r = await fetch("HOME/api/contact", { method: "POST", credentials: "include", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ who: e.target.who.value }) }); p.textContent = r.ok ? "Thank you!" : "It failed."; } catch (x) { console.error(x); p.textContent = "Error: it can't be reached."; } };</script>`, "", ""},
		"one button asks and breaks, the other only breaks": {out + `<button id="a">Refresh</button> <button id="b">Draw</button><script>function draw() { ` + draw + ` } document.getElementById("a").onclick = () => { fetch("HOME/on").catch(() => {}); draw(); }; document.getElementById("b").onclick = () => { draw(); };</script>`, "", "Draw"},
		"it asks ten times a second, and a button breaks": {out + `<button id="b">Draw</button><script>setInterval(() => fetch("HOME/state?t=" + Date.now()).then((r) => r.json()).then((d) => { ` + show("d.state") + ` }).catch(() => {}), 100); document.getElementById("b").onclick = () => { ` + draw + ` };</script>`,
			"GET /state", "Draw"},
		"a lamp by a socket":           {out + `<button id="b">Lamp off</button><script>const s = new WebSocket("HOME/ws".replace("http", "ws")); s.onopen = () => s.send("hello"); document.getElementById("b").onclick = () => s.send("lamp off");</script>`, "socket: hello", ""},
		"a socket that isn't open yet": {out + `<button id="b">Lamp on</button><script>document.getElementById("b").onclick = () => { const s = new WebSocket("HOME/ws".replace("http", "ws")); s.send("lamp on"); ` + show(`"On."`) + ` };</script>`, "", "CONNECTING"},
		"a chat over a socket": {`<ul id="all"></ul><form id="f"><label>Message <input id="m" autocomplete="off"></label><button>Send</button></form><script>const ws = new WebSocket("HOME/ws".replace("http", "ws")); ws.onmessage = (e) => { const li = document.createElement("li"); li.textContent = e.data; document.getElementById("all").append(li); };
document.getElementById("f").addEventListener("submit", (e) => { e.preventDefault(); const m = document.getElementById("m"); if (m.value) { ws.send(m.value); m.value = ""; } });</script>`, "", ""},
		"a search whose results are all it shows": {`<form id="f"><label>Search <input name="q" required></label><button>Search</button></form><ul id="list"></ul><script>document.getElementById("f").onsubmit = async (e) => { e.preventDefault(); const r = await fetch("HOME/api/search?q=" + encodeURIComponent(e.target.q.value)); const d = await r.json();
document.getElementById("list").innerHTML = d.results.map((x) => "<li>" + x.title + "</li>").join(""); };</script>`, "", ""},
		"a question whose answer is all it shows": {`<form id="f"><label>Question <input name="q" required></label><button>Ask</button></form><p id="answer"></p><script>document.getElementById("f").onsubmit = async (e) => { e.preventDefault(); const a = document.getElementById("answer");
try { const r = await fetch("HOME/ask", { method: "POST", body: JSON.stringify({ q: e.target.q.value }) }); const d = await r.json(); a.textContent = d.message.content; } catch (x) { a.textContent = "Error: " + x.message; } };</script>`, "", ""},
		"its own fault beside what it sends as it opens": {out + `<script>fetch("HOME/visit", { method: "POST" }).catch(() => {}); document.getElementById("nope").textContent = "x";</script>`, "", "as it opens, a script breaks"},
		"its own fault once it has sent something":       {out + `<button id="b">Lamp</button><script>document.getElementById("b").onclick = async () => { await fetch("HOME/lamp", { method: "POST", body: "{}" }); showToast("The lamp is on."); };</script>`, "", "showToast is not defined"},
		"a lamp by a picture, a beacon and a worker": {out + `<button id="a">Picture</button> <button id="b">Beacon</button> <button id="c">Worker</button><script>const w = new Worker(URL.createObjectURL(new Blob(["onmessage = () => fetch('HOME/worker', { method: 'POST', body: 'x' })"])));
document.getElementById("a").onclick = () => { new Image().src = "HOME/off.png"; ` + show(`"Asked."`) + ` }; document.getElementById("b").onclick = () => { navigator.sendBeacon("HOME/beacon", "x"); ` + show(`"Sent."`) + ` }; document.getElementById("c").onclick = () => { w.postMessage(1); ` + show(`"Off."`) + ` };</script>`, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			places <- struct{}{}
			defer func() { <-places }()
			home, came := serverAtHome(t)
			w := walkedSite(t, map[string]string{"s.css": walkTestCSS, "index.html": strings.Replace(walkTestPage("At home", strings.ReplaceAll(c.body, "HOME", home)), walkTestNav, "", 1)})
			var said []string
			for _, f := range w.Faults {
				if strings.Contains(f.Say, "break") || strings.Contains(f.Say, "does nothing") || strings.Contains(f.Say, "reached") || strings.Contains(f.Say, "failed") {
					said = append(said, f.Say)
				}
			}
			if got := strings.Join(came(), "|"); got != c.came {
				t.Errorf("the server at home got %q, not %q", got, c.came)
			}
			if all := strings.Join(said, "|"); (c.said == "") != (all == "") || !strings.Contains(all, c.said) {
				t.Errorf("it's said that %q", all)
			}
		})
	}
}
