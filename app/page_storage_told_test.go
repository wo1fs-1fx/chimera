package main

import (
	"strings"
	"testing"
	"time"
)

// Under each page of a chat that saves something it's said how long that lasts, not under the first alone, and in a window of its
// own the page says it.
func TestEachPageThatSavesSaysHowLongItLasts(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	p, _, show := shownLists(t)
	show()
	p.eval(`listIn("0"); 1`)
	p.untilTrue(`told.includes("the first has 0")`, "showing the first")
	p.eval(`listIn("1"); 1`)
	p.untilTrue(`told.includes("the second has 0")`, "showing the second")
	const under = `[...document.querySelectorAll("#messages .preview")].map((x) => (x.nextElementSibling || x).matches(".preview-keeps") && x.nextElementSibling.textContent.includes("is gone once")).join()`
	p.eval(`addTo("the first"); 1`)
	p.untilTrue(`told.at(-1) === "the first has 1" && `+under+` === "true,false"`, "saying it under the one that saved")
	p.eval(`addTo("the second"); 1`)
	p.untilTrue(`told.at(-1) === "the second has 1"`, "saving in the second")
	p.eval(`addTo("the second"); 1`)
	time.Sleep(time.Second)
	if got := p.eval(under + ` + " " + document.querySelectorAll(".preview-keeps").length`); got != "true,true 2" {
		t.Errorf("under which it's said: %s", got)
	}

	// In a window of its own.
	p.call("Page.navigate", map[string]any{"url": p.eval(`document.querySelectorAll("#messages .preview-bar a.btn")[1].href`)})
	p.untilTrue(`location.pathname.startsWith("/preview/") && document.readyState === "complete"`, "open in a window of its own")
	const line = `[...document.documentElement.children].filter((x) => x.textContent.includes("is gone once") && x.getBoundingClientRect().height > 10)`
	time.Sleep(600 * time.Millisecond)
	if n := p.eval(line + `.length`); n != "0" {
		t.Errorf("it's said before anything is saved: %s", n)
	}
	p.eval(`document.getElementById("add").click(); 1`)
	time.Sleep(time.Second)
	if n := p.eval(line + `.length + " " + document.body.children.length`); n != "1 3" {
		t.Errorf("in a window of its own it's said, and the page's own body has: %s", n)
	}
	p.eval(line + `.forEach((x) => x.click()); 1`)
	if n := p.eval(line + `.length`); n != "0" {
		t.Errorf("a click doesn't take it away: %s", n)
	}
}

// On a phone a page that's put to sleep two screens away (phone.js) wakes with what it had.
func TestAPageAsleepOnAPhoneWakesWithWhatItHad(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	p, at, show := shownLists(t)
	p.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 390, "height": 800, "deviceScaleFactor": 2, "mobile": true})
	p.call("Emulation.setTouchEmulationEnabled", map[string]any{"enabled": true, "maxTouchPoints": 5})
	p.call("Page.navigate", map[string]any{"url": at + "/?phone"})
	p.untilTrue(`location.search === "?phone" && typeof S !== "undefined" && !!S && document.readyState === "complete"`, "loaded as on a phone")
	show()
	p.eval(`listIn("1"); 1`)
	p.untilTrue(`told.includes("the second has 0")`, "showing the list")
	p.eval(`addTo("the second"); addTo("the second"); 1`)
	p.untilTrue(`told.at(-1) === "the second has 2"`, "saving two things")
	p.eval(`window.its = document.querySelectorAll("#messages .code")[1].querySelector(".preview"); document.querySelector("#messages").scrollTo(0, 1e6); 1`)
	p.untilTrue(`its.matches(".parked")`, "putting it to sleep")
	p.eval(`listIn("1"); told.length = 0; 1`)
	p.untilTrue(`!its.matches(".parked") && told.some((x) => x.startsWith("the second"))`, "waking it")
	if got := p.eval(`told.join(" > ")`); got != "the second has 2" {
		t.Errorf("awake again: %s", got)
	}
}

// shownLists is a chat with two shopping lists in its replies and a long answer under them, and a way to show it. addTo presses
// Add in the one of that name, listIn brings one into view, and told holds what they say of themselves.
func shownLists(t *testing.T) (p *aPage, at string, show func()) {
	t.Helper()
	const list = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Shopping</title></head><body><h1>Shopping</h1><button id="add">Add</button>
<script>
let items = JSON.parse(localStorage.getItem("items") || "[]");
const say = () => parent.postMessage({ say: "NAME has " + items.length }, "*");
document.getElementById("add").onclick = () => { items.push("Milk"); localStorage.setItem("items", JSON.stringify(items)); say(); };
addEventListener("message", (e) => { if (e.data === "add to NAME") document.getElementById("add").click(); });
say();
</script></body></html>`
	a, srv, sess, _ := chatServer(t)
	reply := func(name string) SessionMessage {
		return SessionMessage{Role: "assistant", Content: "Here it is.\n\n```html\n" + strings.ReplaceAll(list, "NAME", name) + "\n```"}
	}
	if _, err := a.sessions.Edit(sess.ID, func(s *Session) {
		s.Messages = []SessionMessage{{Role: "user", Content: "a list"}, reply("the first"), {Role: "user", Content: "bigger letters"}, reply("the second"),
			{Role: "user", Content: "and what about boilers?"}, {Role: "assistant", Content: strings.Repeat("A boiler heats water, and needs a look once a year.\n\n", 160)}}
	}); err != nil {
		t.Fatal(err)
	}
	p = openPage(t, srv.URL)
	return p, srv.URL, func() {
		p.eval(`document.querySelector("#setup").hidden = true; window.told = []; addEventListener("message", (e) => { if (e.data && e.data.say) told.push(e.data.say); });
window.listIn = (i) => document.querySelectorAll("#messages .code")[i].scrollIntoView({ block: "start" });
window.addTo = (name) => { for (const f of document.querySelectorAll("#messages .preview iframe")) f.contentWindow.postMessage("add to " + name, "*"); }; setView("chat"); 1`)
		p.eval(`openSession("` + sess.ID + `").then(() => 1)`)
		p.untilTrue(`document.querySelectorAll("#messages .code").length === 2`, "drawn")
	}
}
